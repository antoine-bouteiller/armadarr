package downloads_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/downloads"
)

type heldLifecycleSession struct {
	itemSession
	dispatched chan struct{}
	ack        chan struct{}
}

func (s heldLifecycleSession) Delete(ctx context.Context, _ []string, _ bool) error {
	return s.acknowledge(ctx)
}

func (s heldLifecycleSession) Add(ctx context.Context, _ downloadclients.Addition) error {
	return s.acknowledge(ctx)
}

func (s heldLifecycleSession) acknowledge(ctx context.Context) error {
	close(s.dispatched)
	select {
	case <-s.ack:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestDeleteClientOrdersCascadeAfterDispatchedActivity(t *testing.T) {
	for _, operation := range []string{"delete", "grab"} {
		t.Run(operation, func(t *testing.T) {
			t.Parallel()
			pool, err := database.Open(t.Context(), dbtest.New(t))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(pool.Close)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			store := downloadclients.NewStore(pool, nil)
			client, err := store.Create(ctx, downloadclients.Client{
				Name: "box", Kind: downloadclients.KindQbittorrent, Enabled: true, Settings: []byte(`{}`),
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			var movieID int32
			if err := pool.QueryRow(ctx, `
				WITH profile AS (
					INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
					VALUES ('movie','Lifecycle test',true,'[]','DVD',0,0,0,'lifecycle-test') RETURNING id
				)
				INSERT INTO movies(tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
				SELECT 17,'Movie','movie','','en','en','/movies/movie','released',id,now() FROM profile RETURNING id`).Scan(&movieID); err != nil {
				t.Fatal(err)
			}
			item := downloadclients.Item{ID: "existing-item", Name: "Movie", Category: "movies"}
			session := heldLifecycleSession{itemSession{item: item}, make(chan struct{}), make(chan struct{})}
			release := sync.OnceFunc(func() { close(session.ack) })
			defer release()
			drivers := []downloadclients.Driver{staticDriver{session}}
			tracker := activity.NewStore(pool)
			queue := downloadclients.NewQueue(store, drivers, nil)
			queue.SetActivity(tracker, func() activity.Identify {
				return func(context.Context, activity.Item, bool, bool) (activity.Identification, error) {
					return activity.Identification{Media: activity.Media{MovieID: movieID}}, nil
				}
			})
			runCtx, stop := context.WithCancel(ctx)
			_, events := queue.Subscribe(runCtx)
			queueDone := make(chan error, 1)
			go func() { queueDone <- queue.Run(runCtx) }()
			t.Cleanup(func() {
				stop()
				if err := <-queueDone; err != nil {
					t.Error(err)
				}
			})
			service := downloads.New(store, queue, drivers)
			var connected downloadclients.ClientState
			for connected.Status != downloadclients.Connected {
				select {
				case event, ok := <-events:
					if !ok {
						t.Fatal("queue closed before connecting")
					}
					if update, ok := event.(downloadclients.ClientStateChanged); ok {
						connected = update.State
					}
				case <-ctx.Done():
					t.Fatal("queue did not connect")
				}
			}

			const grabbedItem = "added-item"
			applied := make(chan error, 1)
			go func() {
				if operation == "delete" {
					_, err := service.DeleteDownloads(ctx, &pb.DeleteDownloadsRequest{
						ClientId: client.ID, SessionId: connected.SessionID.String(), ItemIds: []string{item.ID}, DeleteFiles: true,
					})
					applied <- err
					return
				}
				// Submit and record under the same gate used by grabbing.
				applied <- tracker.WithClient(ctx, client.ID, func(locked *activity.Locked) error {
					if _, err := queue.AddIdentifiedToSession(ctx, client.ID, connected.SessionID, downloadclients.Addition{Magnet: "magnet:?xt=urn:btih:abc"}); err != nil {
						return err
					}
					return locked.Accepted(ctx, activity.Grab{
						ClientID: client.ID, Media: activity.Media{MovieID: movieID}, ItemID: grabbedItem, InfoHash: grabbedItem,
						SourceTitle: "Other release", Quality: "DVD", Origin: "manual",
					})
				})
			}()
			select {
			case <-session.dispatched:
			case err := <-applied:
				t.Fatalf("operation ended before dispatch: %v", err)
			case <-ctx.Done():
				t.Fatal("operation did not dispatch")
			}

			removing := make(chan struct{})
			removed := make(chan error, 1)
			go func() {
				close(removing)
				_, err := service.DeleteClient(ctx, &pb.DeleteClientRequest{ClientId: client.ID})
				removed <- err
			}()
			<-removing
			select {
			case err := <-removed:
				t.Fatalf("configuration removal returned before acknowledgement: %v", err)
			case <-time.After(200 * time.Millisecond):
			}
			if _, err := store.Get(ctx, client.ID); err != nil {
				t.Errorf("configuration disappeared before acknowledgement: %v", err)
			}
			release()
			for _, done := range []<-chan error{applied, removed} {
				select {
				case err := <-done:
					if err != nil {
						t.Errorf("operation failed: %v", err)
					}
				case <-ctx.Done():
					t.Fatal("operation did not finish after acknowledgement")
				}
			}
			if _, err := store.Get(ctx, client.ID); !errors.Is(err, downloadclients.ErrClientNotFound) {
				t.Fatalf("configuration was not deleted: %v", err)
			}
			if _, _, ok := queue.Session(client.ID); ok {
				t.Error("deleted client retained a running session")
			}
			wantEvent, wantItem, wantBlocks := "download_failed", item.ID, 1
			if operation == "grab" {
				wantEvent, wantItem, wantBlocks = "grabbed", grabbedItem, 0
			}
			var history, blocked int
			if err := pool.QueryRow(ctx, `SELECT
				(SELECT count(*) FROM history WHERE event=$1 AND download_id=$2),
				(SELECT count(*) FROM release_blocklist WHERE movie_id=$3)`, wantEvent, wantItem, movieID).Scan(&history, &blocked); err != nil || history != 1 || blocked != wantBlocks {
				t.Fatalf("acknowledged %s: history=%d, blocklist=%d, err=%v", operation, history, blocked, err)
			}
		})
	}
}
