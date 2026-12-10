package downloadclients

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
)

type queueDriver struct {
	open func(settings, credentials json.RawMessage) (Session, error)
}

func (d queueDriver) Kind() Kind { return KindQbittorrent }
func (d queueDriver) Open(settings, credentials json.RawMessage) (Session, error) {
	return d.open(settings, credentials)
}

type queueSession struct {
	Session
	poll   func(context.Context) ([]Item, error)
	delete func(context.Context, []string, bool) error
	add    func(context.Context, Addition) error
	files  func(context.Context, string) (Manifest, error)
}

func (s queueSession) Poll(ctx context.Context) ([]Item, error) { return s.poll(ctx) }
func (s queueSession) Delete(ctx context.Context, ids []string, deleteFiles bool) error {
	return s.delete(ctx, ids, deleteFiles)
}
func (s queueSession) Add(ctx context.Context, a Addition) error { return s.add(ctx, a) }
func (s queueSession) Files(ctx context.Context, id string) (Manifest, error) {
	return s.files(ctx, id)
}

func TestQueuePollBackoff(t *testing.T) {
	for _, tc := range []struct {
		name  string
		waits []time.Duration
	}{
		{"recovery", []time.Duration{2, 4, 8}},
		{"cap", []time.Duration{2, 4, 8, 16, 32, 60, 60}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var polls atomic.Int32
				item := Item{ID: "x", Name: "fake-item"}
				session := queueSession{poll: func(context.Context) ([]Item, error) {
					calls := int(polls.Add(1))
					switch {
					case calls == 1:
						return []Item{{ID: "old"}}, nil
					case calls <= len(tc.waits)+1:
						return nil, &Error{Reason: Unreachable, Err: errors.New("stub down")}
					default:
						return []Item{item}, nil
					}
				}}
				queue, client := runQueue(t, session)
				sessionID := queue.Snapshot()[0].State.SessionID
				if sessionID == uuid.Nil {
					t.Fatal("opened session has no ID")
				}
				assertClientQueue(t, queue, client.ID, ClientState{Status: Connected, SessionID: sessionID}, Item{ID: "old"})
				time.Sleep(2 * time.Second)
				synctest.Wait()
				assertClientQueue(t, queue, client.ID, ClientState{Status: ConnectionUnreachable, Error: "stub down", SessionID: sessionID}, Item{ID: "old"})

				for i, wait := range tc.waits {
					time.Sleep(wait*time.Second - time.Nanosecond)
					if calls := int(polls.Load()); calls != i+2 {
						t.Fatalf("before retry %d: got %d polls, want %d", i+1, calls, i+2)
					}
					time.Sleep(time.Nanosecond)
					synctest.Wait()
					if calls := int(polls.Load()); calls != i+3 {
						t.Fatalf("after retry %d (%s): got %d polls, want %d", i+1, wait*time.Second, calls, i+3)
					}
				}
				assertClientQueue(t, queue, client.ID, ClientState{Status: Connected, SessionID: sessionID}, item)
				time.Sleep(2 * time.Second)
				synctest.Wait()
				if calls := int(polls.Load()); calls != len(tc.waits)+3 {
					t.Fatalf("after recovery: got %d polls, want %d", calls, len(tc.waits)+3)
				}
			})
		})
	}
}

// runQueue starts queue scheduling without putting PostgreSQL I/O in the synctest bubble.
func runQueue(t *testing.T, session Session) (*Queue, Client) {
	t.Helper()
	queue := NewQueue(nil, []Driver{queueDriver{open: func(_, _ json.RawMessage) (Session, error) { return session, nil }}}, nil)
	client := Client{ID: 1, Kind: KindQbittorrent, Enabled: true}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go queue.run(ctx, []Client{client})
	<-queue.Ready()
	synctest.Wait()
	return queue, client
}

func assertClientQueue(t *testing.T, q *Queue, id int32, state ClientState, items ...Item) {
	t.Helper()
	snapshot := q.Snapshot()
	if len(snapshot) != 1 || snapshot[0].ClientID != id || snapshot[0].State != state || !slices.Equal(snapshot[0].Items, items) {
		t.Fatalf("snapshot = %+v, want client %d with %+v and items %+v", snapshot, id, state, items)
	}
}
