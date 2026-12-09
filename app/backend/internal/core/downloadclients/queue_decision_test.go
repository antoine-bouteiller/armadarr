package downloadclients

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func TestQueueRejectsDecisionForReplacedPendingRemoval(t *testing.T) {
	ctx := t.Context()
	store := newQueueTestStore(t)
	client := createActivityClient(t, store)
	movieID := createActivityMovie(t, store)
	var nextMovieID int32
	if err := store.pool.QueryRow(ctx, `INSERT INTO movies(tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
		SELECT 18,'Replacement movie','replacementmovie','','en','en','/movies/replacement','released',quality_profile_id,now()
		FROM movies WHERE id=$1 RETURNING id`, movieID).Scan(&nextMovieID); err != nil {
		t.Fatal(err)
	}
	const itemID = "shared-hash"
	var items []Item
	currentMovie := movieID
	observe := func(gate *activity.Store) *Queue {
		t.Helper()
		queue := NewQueue(store, nil, nil)
		queue.SetActivity(gate, func() activity.Identify {
			return func(context.Context, activity.Item, bool, bool) (activity.Identification, error) {
				return activity.Identification{Media: activity.Media{MovieID: currentMovie}}, nil
			}
		})
		session := queueSession{poll: func(context.Context) ([]Item, error) { return items, nil }}
		sessionID := uuid.New()
		poller := &clientPoller{session: session, state: ClientState{SessionID: sessionID, Status: Connecting}}
		queue.clients[client.ID] = poller
		if err := queue.poll(ctx, client, poller, session, sessionID); err != nil {
			t.Fatal(err)
		}
		return queue
	}
	issueID := func() int32 {
		t.Helper()
		issues, err := tasks.NewStore(store.pool).ListIssues(ctx, false)
		if err != nil || len(issues) != 1 || issues[0].Reason != "pending_removal" || issues[0].Subject != itemID {
			t.Fatalf("expected one pending-removal issue: %+v (%v)", issues, err)
		}
		return issues[0].ID
	}
	items = []Item{{ID: itemID, Name: "First.Release", Category: "films"}}
	observe(activity.NewStore(store.pool))
	items = nil
	observe(activity.NewStore(store.pool))
	previous := issueID()

	// The torrent returns, is identified differently, then goes missing during the next restart.
	// Even if reporting the intermediate poll failed, its old decision must not bind to the new link.
	if _, err := store.pool.Exec(ctx, `ALTER TABLE issues RENAME TO unavailable_issues`); err != nil {
		t.Fatal(err)
	}
	items = []Item{{ID: itemID, Name: "Replacement.Release", Category: "films"}}
	currentMovie = nextMovieID
	observe(activity.NewStore(store.pool))
	if _, err := store.pool.Exec(ctx, `ALTER TABLE unavailable_issues RENAME TO issues`); err != nil {
		t.Fatal(err)
	}
	items = nil
	gate := activity.NewStore(store.pool)
	queue := observe(gate)
	replacement := issueID()
	if err := queue.ResolveRemoval(ctx, client.ID, itemID, previous, true); !errors.Is(err, activity.ErrConflict) {
		t.Fatalf("delayed blocklist choice = %v; want attribution conflict", err)
	}
	links, err := gate.Reservations(ctx)
	if err != nil || len(links) != 1 || links[0].MovieID != nextMovieID || !links[0].Pending {
		t.Fatalf("stale choice changed the replacement coverage: %+v (%v)", links, err)
	}
	var history, blocks int
	if err := store.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM history), (SELECT count(*) FROM release_blocklist)`).Scan(&history, &blocks); err != nil || history != 0 || blocks != 0 {
		t.Fatalf("automatic identification or stale choice wrote history/blocklist: %d/%d (%v)", history, blocks, err)
	}
	if err := queue.ResolveRemoval(ctx, client.ID, itemID, replacement, true); err != nil {
		t.Fatalf("current decision rejected: %v", err)
	}
	blocked, err := gate.Blocked(ctx, activity.Media{MovieID: nextMovieID}, "Replacement.Release", 0, itemID)
	if err != nil || !blocked {
		t.Fatalf("fresh decision did not blocklist the replacement: %t (%v)", blocked, err)
	}
}
