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

func TestQueueFilesReadsTheExpectedSessionWhilePollIsInFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		want := Manifest{SavePath: "/srv/downloads", Files: []ManifestFile{{Name: "a/b.mkv", Size: 3, Priority: 1, Progress: 1}}}
		typed := &Error{Reason: Unreachable, Err: errors.New("client down")}
		var asked []string
		queue, client := runQueue(t, queueSession{
			poll: func(ctx context.Context) ([]Item, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			},
			files: func(_ context.Context, id string) (Manifest, error) {
				asked = append(asked, id)
				if id == "down" {
					return Manifest{}, typed
				}
				return want, nil
			},
		})
		sessionID := queue.Snapshot()[0].State.SessionID

		got, err := queue.Files(t.Context(), client.ID, sessionID, "item")
		if err != nil || got.SavePath != want.SavePath || !slices.Equal(got.Files, want.Files) {
			t.Fatalf("Files = %+v, %v; want %+v", got, err, want)
		}
		if _, err := queue.Files(t.Context(), client.ID, sessionID, "down"); !errors.Is(err, typed) {
			t.Fatalf("Files on a failing client = %v, want the driver's error", err)
		}
		if !slices.Equal(asked, []string{"item", "down"}) {
			t.Fatalf("session was asked for %v", asked)
		}
	})
}

func TestQueueFilesRefusesAnotherSessionWithoutCallingIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls int
		queue, client := runQueue(t, queueSession{
			poll: func(context.Context) ([]Item, error) { return nil, nil },
			files: func(context.Context, string) (Manifest, error) {
				calls++
				return Manifest{}, nil
			},
		})

		for name, id := range map[string]uuid.UUID{"replaced": uuid.New(), "none": uuid.Nil} {
			if _, err := queue.Files(t.Context(), client.ID, id, "item"); !errors.Is(err, ErrSessionChanged) {
				t.Fatalf("%s session: Files = %v, want %v", name, err, ErrSessionChanged)
			}
		}
		if calls != 0 {
			t.Fatalf("session was called %d times", calls)
		}
	})
}

// A manifest read from a session that the client replaced meanwhile describes an obsolete client.
func TestQueueFilesDiscardsAManifestReadAcrossASessionReplacement(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reading, finish := make(chan struct{}), make(chan struct{})
		old := queueSession{
			poll: func(ctx context.Context) ([]Item, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			},
			files: func(context.Context, string) (Manifest, error) {
				close(reading)
				<-finish
				return Manifest{SavePath: "/old"}, nil
			},
		}
		replacement := queueSession{poll: func(ctx context.Context) ([]Item, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}}
		queue := NewQueue(nil, []Driver{queueDriver{open: func(settings, _ json.RawMessage) (Session, error) {
			if string(settings) == `"old"` {
				return old, nil
			}
			return replacement, nil
		}}}, nil)
		client := Client{ID: 1, Enabled: true, Kind: KindQbittorrent, Settings: json.RawMessage(`"old"`)}
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		go queue.run(ctx, []Client{client})
		<-queue.Ready()
		synctest.Wait()
		sessionID := queue.Snapshot()[0].State.SessionID

		done := make(chan error, 1)
		go func() {
			_, err := queue.Files(ctx, client.ID, sessionID, "item")
			done <- err
		}()
		<-reading
		client.Settings = json.RawMessage(`"new"`)
		queue.Start(client)
		close(finish)

		if err := <-done; !errors.Is(err, ErrSessionChanged) {
			t.Fatalf("Files across a replacement = %v, want %v", err, ErrSessionChanged)
		}
	})
}
