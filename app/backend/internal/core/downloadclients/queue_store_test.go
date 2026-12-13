package downloadclients

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

func TestQueueLoadsPersistedClientsAndShutsDown(t *testing.T) {
	store := newQueueTestStore(t)
	otherCipher, err := secrets.New(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	otherStore := NewStore(store.pool, otherCipher)
	const password = `{"password":"test-password"}`
	plain := createQueueTestClient(t, store, "plain", true, nil)
	sealed := createQueueTestClient(t, store, "sealed", true, json.RawMessage(password))
	broken := createQueueTestClient(t, otherStore, "broken", true, json.RawMessage(password))
	disabled := createQueueTestClient(t, store, "disabled", false, nil)

	opened := map[string]string{}
	pollCanceled := make(chan struct{}, 2)
	pollStarted := make(chan struct{}, 2)
	waitToExit := make(chan struct{})
	release := sync.OnceFunc(func() { close(waitToExit) })
	queue := NewQueue(store, []Driver{queueDriver{open: func(settings, credentials json.RawMessage) (Session, error) {
		opened[string(settings)] = string(credentials)
		return queueSession{poll: func(ctx context.Context) ([]Item, error) {
			pollStarted <- struct{}{}
			<-ctx.Done()
			pollCanceled <- struct{}{}
			<-waitToExit
			return nil, ctx.Err()
		}}, nil
	}}}, nil)
	watchCtx := t.Context()
	ctx, cancel := context.WithTimeout(watchCtx, 5*time.Second)
	done := make(chan error, 1)
	t.Cleanup(func() {
		cancel()
		release()
		if err := <-done; err != nil {
			t.Errorf("Run during cleanup: %v", err)
		}
	})
	go func() {
		defer close(done)
		done <- queue.Run(ctx)
	}()
	select {
	case <-queue.Ready():
	case err := <-done:
		t.Fatalf("Run returned before readiness: %v", err)
	case <-ctx.Done():
		t.Fatal("pollers not initialized before timeout")
	}
	wantOpened := map[string]string{string(plain.Settings): "", string(sealed.Settings): password}
	if !maps.Equal(opened, wantOpened) {
		t.Fatal("driver did not open exactly the enabled clients with readable credentials")
	}

	snapshot, events := queue.Subscribe(watchCtx)
	wantStates := map[int32]ClientState{
		plain.ID:  {Status: Connecting},
		sealed.ID: {Status: Connecting},
		broken.ID: {Status: ConnectionUnreachable, Error: "stored credentials cannot be decrypted, enter them again"},
	}
	states := make(map[int32]ClientState, len(snapshot.Queues))
	for _, row := range snapshot.Queues {
		if row.ClientID == plain.ID || row.ClientID == sealed.ID {
			if row.State.SessionID == uuid.Nil {
				t.Fatalf("opened session for %d has no ID", row.ClientID)
			}
			state := wantStates[row.ClientID]
			state.SessionID = row.State.SessionID
			wantStates[row.ClientID] = state
		}
		states[row.ClientID] = row.State
	}
	if !maps.Equal(states, wantStates) {
		t.Fatalf("startup states = %+v, want %+v", states, wantStates)
	}
	for _, tc := range []struct {
		id   int32
		want error
	}{
		{disabled.ID, ErrClientDisabled},
		{broken.ID, ErrClientUnavailable},
		{0, ErrClientNotFound},
	} {
		if err := queue.Pause(ctx, tc.id, []string{"x"}); !errors.Is(err, tc.want) {
			t.Fatalf("action on client %d: got %v, want %v", tc.id, err, tc.want)
		}
		if tc.id == broken.ID {
			continue // a client with no session reports a session change to a caller that names one
		}
		if _, err := queue.Files(ctx, tc.id, uuid.New(), "x"); !errors.Is(err, tc.want) {
			t.Fatalf("files on client %d: got %v, want %v", tc.id, err, tc.want)
		}
	}
	for range 2 {
		select {
		case <-pollStarted:
		case <-ctx.Done():
			t.Fatal("healthy sessions did not start polling")
		}
	}

	cancel()
	for range 2 {
		select {
		case <-pollCanceled:
		case <-time.After(5 * time.Second):
			t.Fatal("root cancellation did not reach every poller")
		}
	}
	select {
	case err := <-done:
		t.Fatalf("Run returned before its pollers stopped: %v", err)
	default:
	}
	release()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run after cancellation: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
	assertEventsClosed(t, events)
	_, late := queue.Subscribe(watchCtx)
	assertEventsClosed(t, late)
}

func TestQueuePollsFromLoadedCredentialsWithoutDatabase(t *testing.T) {
	store := newQueueTestStore(t)
	const password = `{"password":"test-password"}`
	client := createQueueTestClient(t, store, "sealed", true, json.RawMessage(password))
	clients, err := store.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	store.pool.Close()

	synctest.Test(t, func(t *testing.T) {
		queue := NewQueue(store, []Driver{queueDriver{open: func(settings, credentials json.RawMessage) (Session, error) {
			if !bytes.Equal(settings, client.Settings) || string(credentials) != password {
				return nil, errors.New("driver did not receive settings and credentials from the loaded client")
			}
			return queueSession{poll: func(context.Context) ([]Item, error) { return nil, nil }}, nil
		}}}, tasks.NewStore(store.pool).Reporter("downloads.poller"))
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go queue.run(ctx, clients)
		<-queue.Ready()
		synctest.Wait()
		assertClientQueue(t, queue, client.ID, ClientState{Status: Connected, SessionID: queue.Snapshot()[0].State.SessionID})
	})
}

func TestQueueStartupErrorDoesNotSignalReady(t *testing.T) {
	store := newQueueTestStore(t)
	store.pool.Close()
	queue := NewQueue(store, nil, nil)
	_, events := queue.Subscribe(t.Context())
	if err := queue.Run(t.Context()); err == nil {
		t.Fatal("Run did not report failed client listing")
	}
	select {
	case <-queue.Ready():
		t.Fatal("failed startup signalled readiness")
	default:
	}
	assertEventsClosed(t, events)
}

func newQueueTestStore(t *testing.T) *Store {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cipher, err := secrets.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	return NewStore(pool, cipher)
}

func createQueueTestClient(t *testing.T, store *Store, name string, enabled bool, credentials json.RawMessage) Client {
	t.Helper()
	client, err := store.Create(t.Context(), Client{
		Name: name, Enabled: enabled, Kind: KindQbittorrent, Settings: json.RawMessage(`"` + name + `"`),
	}, credentials)
	if err != nil {
		t.Fatal(err)
	}
	return client
}
