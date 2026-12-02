package downloadclients

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/google/uuid"
)

func TestQueueReplacementKeepsInFlightAction(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pollStarted := make(chan struct{})
		pollCanceled := make(chan struct{})
		actionStarted := make(chan struct{})
		finishAction := make(chan struct{})
		oldSession := queueSession{
			poll: func(ctx context.Context) ([]Item, error) {
				close(pollStarted)
				<-ctx.Done()
				close(pollCanceled)
				return []Item{{ID: "obsolete"}}, nil
			},
			pause: func(ctx context.Context, _ []string) error {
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
		newSession := queueSession{
			poll:  func(context.Context) ([]Item, error) { return nil, nil },
			pause: func(context.Context, []string) error { return typed },
		}
		q := NewQueue(nil, []Driver{queueDriver{open: func(settings, _ json.RawMessage) (Session, error) {
			if string(settings) == `"old"` {
				return oldSession, nil
			}
			return newSession, nil
		}}})
		client := Client{ID: uuid.New(), Enabled: true, Kind: KindQbittorrent, Settings: json.RawMessage(`"old"`)}
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		go q.run(ctx, []Client{client})
		<-q.Ready()
		<-pollStarted
		_, events := q.Subscribe(ctx)

		actionDone := make(chan error, 1)
		go func() { actionDone <- q.Pause(ctx, client.ID, []string{"x"}) }()
		<-actionStarted
		client.Settings = json.RawMessage(`"new"`)
		q.Start(client)
		select {
		case <-pollCanceled:
		default:
			t.Fatal("Start returned without stopping the previous poll")
		}
		synctest.Wait()
		if err := q.Pause(ctx, client.ID, []string{"x"}); !errors.Is(err, typed) {
			t.Fatalf("action on new session: got %v, want typed driver error", err)
		}
		want := ClientStateChanged{ClientID: client.ID, State: ClientState{Status: Connected}}
		if got := nextQueueEvent(t, events); got != want {
			t.Fatalf("first event after replacement: got %+v, want %+v", got, want)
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
