package downloadclients

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
)

func TestDeleteClientRetriesAcknowledgedRemoval(t *testing.T) {
	for _, state := range []string{"active", "disabled"} {
		t.Run(state, func(t *testing.T) {
			store := newQueueTestStore(t)
			client := createActivityClient(t, store)
			movieID := createActivityMovie(t, store)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()

			// Fail after the blocklist insert, so the transaction must preserve the link and roll everything back.
			if _, err := store.pool.Exec(ctx, `ALTER TABLE history ADD CONSTRAINT refuse_failure CHECK (event <> 'download_failed')`); err != nil {
				t.Fatal(err)
			}
			item := Item{ID: "tracked-item", Category: "films", Name: "The tracked movie"}
			var deletes atomic.Int32
			queue := runActivityQueue(t, store, activity.NewStore(store.pool), queueSession{
				poll: func(context.Context) ([]Item, error) {
					if deletes.Load() != 0 {
						// Do not let a poll retry the write on behalf of the lifecycle operation.
						return nil, errors.New("client offline after acknowledging delete")
					}
					return []Item{item}, nil
				},
				delete: func(context.Context, []string, bool) error {
					deletes.Add(1)
					return nil
				},
			}, func() activity.Identify {
				return func(context.Context, activity.Item, bool, bool) (activity.Identification, error) {
					return activity.Identification{Media: activity.Media{MovieID: movieID}}, nil
				}
			})
			view := waitActivityQueue(ctx, t, queue, func(view ClientQueue) bool { return view.State.Status == Connected })
			if err := queue.Delete(ctx, client.ID, view.State.SessionID, []string{item.ID}, false); err == nil || deletes.Load() != 1 {
				t.Fatalf("delete: got %v, dispatched %d times; want storage failure after acknowledgement", err, deletes.Load())
			}

			assertEvidence := func(wantLinks, wantRecorded int) {
				t.Helper()
				var links, history, blocks int
				if err := store.pool.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM activity_links WHERE client_id=$1 AND item_id=$2),
			(SELECT count(*) FROM history WHERE movie_id=$3 AND download_id=$2 AND event='download_failed'
				AND data::jsonb->>'origin'='armadarr' AND data::jsonb->>'blocklisted'='true'),
			(SELECT count(*) FROM release_blocklist WHERE movie_id=$3 AND info_hash=$2)`, client.ID, item.ID, movieID).Scan(&links, &history, &blocks); err != nil {
					t.Fatal(err)
				}
				if links != wantLinks || history != wantRecorded || blocks != wantRecorded {
					t.Fatalf("links=%d, removal history=%d, blocklist=%d; want %d, %d, %d", links, history, blocks, wantLinks, wantRecorded, wantRecorded)
				}
			}
			assertEvidence(1, 0)
			if state == "disabled" {
				client.Enabled = false
				disabled, err := store.Update(ctx, client, nil)
				if err != nil {
					t.Fatal(err)
				}
				queue.Start(disabled)
				if _, _, running := queue.Session(client.ID); running {
					t.Fatal("disabled client still has a running session")
				}
			}
			if err := queue.DeleteClient(ctx, client.ID); err == nil {
				t.Fatal("configuration deletion succeeded while acknowledgement could not be recorded")
			}
			if _, err := store.Get(ctx, client.ID); err != nil {
				t.Fatalf("failed deletion did not preserve configuration: %v", err)
			}
			assertEvidence(1, 0)

			if _, err := store.pool.Exec(ctx, `ALTER TABLE history DROP CONSTRAINT refuse_failure`); err != nil {
				t.Fatal(err)
			}
			if err := queue.DeleteClient(ctx, client.ID); err != nil {
				t.Fatalf("retry configuration deletion: %v", err)
			}
			if _, err := store.Get(ctx, client.ID); !errors.Is(err, ErrClientNotFound) {
				t.Fatalf("configuration lookup after retry: %v; want not found", err)
			}
			assertEvidence(0, 1)
			if got := deletes.Load(); got != 1 {
				t.Fatalf("retry redispatched the acknowledged delete: %d dispatches", got)
			}
		})
	}
}
