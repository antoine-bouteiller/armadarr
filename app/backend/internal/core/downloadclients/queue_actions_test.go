package downloadclients

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/google/uuid"
)

func TestQueueReplacementKeepsInFlightDelete(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pollStarted := make(chan struct{})
		pollCanceled := make(chan struct{})
		pollReplacement := make(chan struct{})
		actionStarted := make(chan struct{})
		finishAction := make(chan struct{})
		oldSession := queueSession{
			poll: func(ctx context.Context) ([]Item, error) {
				close(pollStarted)
				<-ctx.Done()
				close(pollCanceled)
				return []Item{{ID: "obsolete"}}, nil
			},
			delete: func(ctx context.Context, _ []string, _ bool) error {
				close(actionStarted)
				select {
				case <-finishAction:
					return ctx.Err()
				case <-ctx.Done():
					return ctx.Err()
				}
			},
		}
		typed := &Error{Reason: Unauthorized, Err: errors.New("sign in again")}
		newItem := Item{ID: "replacement"}
		newSession := queueSession{
			poll: func(ctx context.Context) ([]Item, error) {
				select {
				case <-pollReplacement:
					return []Item{newItem}, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			},
			delete: func(context.Context, []string, bool) error { return typed },
		}
		queue := NewQueue(nil, []Driver{queueDriver{open: func(settings, _ json.RawMessage) (Session, error) {
			if string(settings) == `"old"` {
				return oldSession, nil
			}
			return newSession, nil
		}}}, nil)
		client := Client{ID: 1, Enabled: true, Kind: KindQbittorrent, Settings: json.RawMessage(`"old"`)}
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		go queue.run(ctx, []Client{client})
		<-queue.Ready()
		<-pollStarted
		snapshot, events := queue.Subscribe(ctx)
		oldState := snapshot[0].State
		if oldState.Status != Connecting || oldState.SessionID == uuid.Nil {
			t.Fatalf("old session state = %+v, want Connecting with a session ID", oldState)
		}

		actionDone := make(chan error, 1)
		go func() { actionDone <- queue.Delete(ctx, client.ID, oldState.SessionID, []string{"x"}, true) }()
		<-actionStarted
		client.Settings = json.RawMessage(`"new"`)
		queue.Start(client)
		select {
		case <-pollCanceled:
		default:
			t.Fatal("Start returned without stopping the previous poll")
		}
		stateEvent := nextQueueEvent(t, events)
		got, ok := stateEvent.(ClientStateChanged)
		newID := got.State.SessionID
		if !ok || got.ClientID != client.ID || got.State.Status != Connecting || newID == oldState.SessionID || newID == uuid.Nil {
			t.Fatalf("replacement must publish a new session ID even while Connecting: got %+v", stateEvent)
		}
		if err := queue.Delete(ctx, client.ID, oldState.SessionID, []string{"x"}, true); !errors.Is(err, ErrSessionChanged) {
			t.Fatalf("delete with stale ID while replacement is Connecting: got %v, want %v", err, ErrSessionChanged)
		}
		if _, err := queue.AddIdentifiedToSession(ctx, client.ID, oldState.SessionID, Addition{Magnet: "magnet:?xt=urn:btih:abc"}); !errors.Is(err, ErrSessionChanged) {
			t.Fatalf("add after replacement = %v, want ErrSessionChanged", err)
		}
		close(pollReplacement)
		synctest.Wait()
		if err := queue.Delete(ctx, client.ID, newID, []string{"x"}, true); !errors.Is(err, typed) {
			t.Fatalf("delete on new session: got %v, want typed driver error", err)
		}
		diff := nextQueueEvent(t, events)
		if got, ok := diff.(ItemsChanged); !ok || got.ClientID != client.ID ||
			!slices.Equal(got.Upserted, []Item{newItem}) || len(got.Removed) != 0 {
			t.Fatalf("replacement must publish its items before Connected: got %+v", diff)
		}
		want := ClientStateChanged{ClientID: client.ID, State: ClientState{Status: Connected, SessionID: newID}}
		if got := nextQueueEvent(t, events); got != want {
			t.Fatalf("state after replacement poll: got %+v, want %+v", got, want)
		}
		select {
		case err := <-actionDone:
			t.Fatalf("replacing poller ended action before its own completion: %v", err)
		default:
		}
		close(finishAction)
		if err := <-actionDone; err != nil {
			t.Fatalf("action on old session: %v", err)
		}
		select {
		case event := <-events:
			t.Fatalf("unexpected action event: %+v", event)
		default:
		}
	})
}

func TestQueueValidatesAddSource(t *testing.T) {
	const magnet = "magnet:?xt=urn:btih:abc"
	const limit = 8 << 20
	cases := []struct {
		name string
		in   Addition
		ok   bool
	}{
		{"no source", Addition{}, false},
		{"two sources", Addition{Magnet: magnet, TorrentFile: []byte("x")}, false},
		{"URL", Addition{Magnet: "https://example.org/a.torrent?xt=urn:btih:abc"}, false},
		{"two lines", Addition{Magnet: magnet + "\n" + magnet}, false},
		{"missing xt", Addition{Magnet: "magnet:?dn=abc"}, false},
		{"empty hash", Addition{Magnet: "magnet:?xt=urn:btih:"}, false},
		{"oversized file", Addition{TorrentFile: make([]byte, limit+1)}, false},
		{"btih magnet", Addition{Magnet: magnet, Category: "movies"}, true},
		{"btmh magnet", Addition{Magnet: "magnet:?dn=abc&xt=urn%3Abtmh%3A1220abcd"}, true},
		{"file at limit", Addition{TorrentFile: make([]byte, limit)}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				calls := 0
				q, client := runQueue(t, queueSession{
					poll: func(context.Context) ([]Item, error) { return nil, nil },
					add:  func(context.Context, Addition) error { calls++; return nil },
				})
				err := q.Add(t.Context(), client.ID, tc.in)
				if tc.ok {
					if err != nil || calls != 1 {
						t.Fatalf("valid addition: %d driver calls, error %v", calls, err)
					}
				} else if !errors.Is(err, ErrInvalidAddition) || calls != 0 {
					t.Fatalf("invalid addition: %d driver calls, error %v", calls, err)
				}
			})
		})
	}
}
