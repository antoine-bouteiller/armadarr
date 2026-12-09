package downloadclients

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
)

func TestQueueFailedPollRetainsTrackedCoverage(t *testing.T) {
	t.Parallel()
	store := newQueueTestStore(t)
	client := createActivityClient(t, store)
	movieID := createActivityMovie(t, store)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	gate := activity.NewStore(store.pool)
	item := Item{ID: "Opaque-Item", Category: "films", Name: "The tracked movie"}
	poll := 0
	queue := runActivityQueue(t, store, gate, queueSession{poll: func(context.Context) ([]Item, error) {
		poll++
		if poll == 1 {
			return []Item{item}, nil
		}
		if poll == 2 {
			return nil, errors.New("client disconnected")
		}
		return nil, nil
	}}, func() activity.Identify {
		return func(_ context.Context, _ activity.Item, movie, series bool) (activity.Identification, error) {
			if !movie || series {
				return activity.Identification{}, errors.New("wrong category supplied to matcher")
			}
			return activity.Identification{Media: activity.Media{MovieID: movieID}}, nil
		}
	})
	waitActivityQueue(ctx, t, queue, func(view ClientQueue) bool {
		return view.State.Status == Connected && len(view.Items) == 1 && view.Items[0].Link != nil
	})
	view := waitActivityQueue(ctx, t, queue, func(view ClientQueue) bool { return view.State.Status == ConnectionUnreachable })
	if len(view.Items) != 1 || view.Items[0].Link.MovieID != movieID {
		t.Fatalf("failed poll changed the last linked queue: %+v", view)
	}
	links, err := gate.Reservations(ctx)
	if err != nil || len(links) != 1 || links[0].MovieID != movieID || !gate.Present(client.ID, item.ID) {
		t.Fatalf("failed poll lost the reservation or presence: %+v, %v", links, err)
	}
	assertReady := func(view ClientQueue, want bool) {
		t.Helper()
		if err := gate.WithClient(ctx, client.ID, func(locked *activity.Locked) error {
			if got := locked.Ready(view.State.SessionID); got != want {
				t.Errorf("activity ready while queue is %v = %t; want %t", view.State.Status, got, want)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	assertReady(view, false)
	view = waitActivityQueue(ctx, t, queue, func(view ClientQueue) bool { return view.State.Status == Connected && len(view.Items) == 0 })
	assertReady(view, true)
	blocked, err := gate.Blocked(ctx, activity.Media{MovieID: movieID}, item.Name, 0, item.ID)
	if err != nil || blocked || gate.Present(client.ID, item.ID) {
		t.Fatalf("ordinary disappearance should release the torrent without blocklisting: %v", err)
	}
}

func createActivityClient(t *testing.T, store *Store) Client {
	t.Helper()
	client, err := store.Create(t.Context(), Client{
		Name: "activity test client", Kind: KindQbittorrent, Enabled: true,
		Settings: json.RawMessage(`{"movie_category":"films","series_category":""}`),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func createActivityMovie(t *testing.T, store *Store) int32 {
	t.Helper()
	var id int32
	if err := store.pool.QueryRow(t.Context(), `
		WITH profile AS (
			INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
			VALUES ('movie','Activity test',true,'[]','DVD',0,0,0,'activity-test') RETURNING id
		)
		INSERT INTO movies(tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
		SELECT 17,'The tracked movie','thetrackedmovie','','en','en','/movies/tracked','released',id,now() FROM profile RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func runActivityQueue(t *testing.T, store *Store, gate *activity.Store, session Session, identify func() activity.Identify) *Queue {
	t.Helper()
	return runActivityQueueWithDriver(t, store, gate, queueDriver{open: func(_, _ json.RawMessage) (Session, error) { return session, nil }}, identify)
}

func runActivityQueueWithDriver(t *testing.T, store *Store, gate *activity.Store, driver Driver, identify func() activity.Identify) *Queue {
	t.Helper()
	queue := NewQueue(store, []Driver{driver}, nil)
	queue.SetActivity(gate, identify)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- queue.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("queue shutdown: %v", err)
		}
	})
	return queue
}

func waitActivityQueue(ctx context.Context, t *testing.T, queue *Queue, match func(ClientQueue) bool) ClientQueue {
	t.Helper()
	watch, cancel := context.WithCancel(ctx)
	defer cancel()
	_, events := queue.Subscribe(watch)
	for {
		for _, view := range queue.Snapshot() {
			if match(view) {
				return view
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("queue never reached expected state: %+v", queue.Snapshot())
		case _, ok := <-events:
			if !ok {
				t.Fatal("queue subscription ended early")
			}
		}
	}
}

func TestQueueDeleteSharesActivityGateAndBlocklistsOnlyAcknowledgedRemoval(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	store := newQueueTestStore(t)
	client := createActivityClient(t, store)
	movieID := createActivityMovie(t, store)
	gate := activity.NewStore(store.pool)
	item := Item{ID: "opaque-hash", Category: "films", Name: "The tracked movie"}
	stale := Item{ID: "gone-hash", Category: "films", Name: "Already gone"}
	var deleted, external atomic.Bool
	calls := make(chan []string, 3)
	refusal := errors.New("refused")
	queue := runActivityQueue(t, store, gate, queueSession{
		poll: func(context.Context) ([]Item, error) {
			var items []Item
			if !deleted.Load() {
				items = append(items, item)
			}
			if !external.Load() {
				items = append(items, stale)
			}
			return items, nil
		},
		delete: func(_ context.Context, ids []string, _ bool) error {
			calls <- ids
			if len(calls) == 1 {
				return refusal
			}
			deleted.Store(true)
			return nil
		},
	}, func() activity.Identify {
		return func(context.Context, activity.Item, bool, bool) (activity.Identification, error) {
			return activity.Identification{Media: activity.Media{MovieID: movieID}}, nil
		}
	})
	view := waitActivityQueue(ctx, t, queue, func(view ClientQueue) bool { return view.State.Status == Connected })
	deleteItem := func(ctx context.Context) error {
		return queue.Delete(ctx, client.ID, view.State.SessionID, []string{item.ID, stale.ID}, false)
	}
	if err := gate.WithClient(ctx, client.ID, func(*activity.Locked) error {
		waiting, stop := context.WithTimeout(ctx, 100*time.Millisecond)
		defer stop()
		if err := deleteItem(waiting); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("delete while submission holds gate = %v; want deadline exceeded", err)
		}
		if len(calls) != 0 {
			t.Error("delete reached the driver before the activity gate was available")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	assertBlocked := func(item Item, want bool) {
		t.Helper()
		blocked, err := gate.Blocked(ctx, activity.Media{MovieID: movieID}, item.Name, 0, item.ID)
		if err != nil || blocked != want {
			t.Fatalf("blocklisted = %t, %v; want %t", blocked, err, want)
		}
	}
	if err := deleteItem(ctx); !errors.Is(err, refusal) {
		t.Fatalf("delete = %v; want client refusal", err)
	}
	assertBlocked(item, false)
	external.Store(true)
	if err := deleteItem(ctx); err != nil {
		t.Fatalf("confirmed delete: %v", err)
	}
	assertBlocked(item, true)
	assertBlocked(stale, false)
	<-calls // Refused request while both were still present.
	if got := <-calls; !slices.Equal(got, []string{item.ID}) {
		t.Fatalf("acknowledged delete sent %v; want only %s", got, item.ID)
	}
	waitActivityQueue(ctx, t, queue, func(view ClientQueue) bool { return len(view.Items) == 0 })
	var failures int
	if err := store.pool.QueryRow(ctx, `SELECT count(*) FROM history WHERE download_id=$1 AND event='download_failed' AND data::jsonb->>'origin'='external'`, stale.ID).Scan(&failures); err != nil || failures != 1 {
		t.Fatalf("external removal history = %d, %v", failures, err)
	}
}

func TestQueueReplacementRequiresItsOwnObservationForDelete(t *testing.T) {
	t.Parallel()
	store := newQueueTestStore(t)
	client := createActivityClient(t, store)
	movieID := createActivityMovie(t, store)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	gate := activity.NewStore(store.pool)
	oldItem := Item{ID: "old-item", Category: "films", Name: "Old release"}
	newItem := Item{ID: "new-item", Category: "films", Name: "New release"}
	var recovered atomic.Bool
	calls := make(chan string, 2)
	driver := queueDriver{open: func(settings, _ json.RawMessage) (Session, error) {
		if string(settings) == string(client.Settings) {
			return queueSession{poll: func(context.Context) ([]Item, error) { return []Item{oldItem}, nil }}, nil
		}
		return queueSession{
			poll: func(context.Context) ([]Item, error) {
				if !recovered.Load() {
					return nil, errors.New("replacement unreachable")
				}
				return []Item{newItem}, nil
			},
			delete: func(_ context.Context, ids []string, _ bool) error {
				calls <- ids[0]
				return nil
			},
		}, nil
	}}
	queue := runActivityQueueWithDriver(t, store, gate, driver, func() activity.Identify {
		return func(context.Context, activity.Item, bool, bool) (activity.Identification, error) {
			return activity.Identification{Media: activity.Media{MovieID: movieID}}, nil
		}
	})
	oldView := waitActivityQueue(ctx, t, queue, func(view ClientQueue) bool { return view.State.Status == Connected })
	replacement := client
	replacement.Settings = json.RawMessage(`{"url":"http://replacement.test","movie_category":"films"}`)
	queue.Start(replacement)
	newView := waitActivityQueue(ctx, t, queue, func(view ClientQueue) bool {
		return view.State.SessionID != oldView.State.SessionID && view.State.Status == ConnectionUnreachable
	})
	if len(newView.Items) != 1 || newView.Items[0].ID != oldItem.ID || newView.Items[0].Link == nil {
		t.Fatalf("expected the replacement to display the last linked queue: %+v", newView)
	}
	if err := queue.Delete(ctx, client.ID, newView.State.SessionID, []string{oldItem.ID}, false); !errors.Is(err, ErrClientUnavailable) {
		t.Errorf("delete before replacement's first successful poll = %v; want unavailable", err)
	}
	if len(calls) != 0 {
		t.Error("delete dispatched on the replacement using the old queue view")
	}
	blocked, err := gate.Blocked(ctx, activity.Media{MovieID: movieID}, oldItem.Name, 0, oldItem.ID)
	if err != nil || blocked {
		t.Errorf("old-generation item was blocklisted: %t, %v", blocked, err)
	}
	recovered.Store(true)
	waitActivityQueue(ctx, t, queue, func(view ClientQueue) bool {
		return view.State.SessionID == newView.State.SessionID && view.State.Status == Connected && len(view.Items) == 1 && view.Items[0].ID == newItem.ID
	})
	if err := queue.Delete(ctx, client.ID, newView.State.SessionID, []string{newItem.ID}, false); err != nil {
		t.Fatalf("delete after replacement's successful poll: %v", err)
	}
	blocked, err = gate.Blocked(ctx, activity.Media{MovieID: movieID}, newItem.Name, 0, newItem.ID)
	if err != nil || !blocked {
		t.Fatalf("new-generation delete did not blocklist its own item: %t, %v", blocked, err)
	}
}

func TestQueuePreservesAcknowledgedDelete(t *testing.T) {
	for _, change := range []string{"cancel", "replace"} {
		t.Run(change, func(t *testing.T) {
			store := newQueueTestStore(t)
			client := createActivityClient(t, store)
			movieID := createActivityMovie(t, store)
			ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
			defer stop()
			item := Item{ID: "tracked", Category: "films"}
			request, cancel := context.WithCancel(ctx)
			defer cancel()
			var deleted atomic.Bool
			dispatched, acknowledge := make(chan struct{}), make(chan struct{})
			queue := runActivityQueue(t, store, activity.NewStore(store.pool), queueSession{
				poll: func(context.Context) ([]Item, error) {
					if deleted.Load() {
						return nil, nil
					}
					return []Item{item}, nil
				},
				delete: func(ctx context.Context, _ []string, _ bool) error {
					close(dispatched)
					select {
					case <-acknowledge:
					case <-ctx.Done():
						return ctx.Err()
					}
					deleted.Store(true)
					if change == "cancel" {
						cancel()
					}
					return nil
				},
			}, func() activity.Identify {
				return func(context.Context, activity.Item, bool, bool) (activity.Identification, error) {
					return activity.Identification{Media: activity.Media{MovieID: movieID}}, nil
				}
			})
			view := waitActivityQueue(ctx, t, queue, func(view ClientQueue) bool { return view.State.Status == Connected })
			done := make(chan error, 1)
			go func() { done <- queue.Delete(request, client.ID, view.State.SessionID, []string{item.ID}, false) }()
			select {
			case <-dispatched:
			case err := <-done:
				t.Fatalf("delete ended before dispatch: %v", err)
			case <-ctx.Done():
				t.Fatal("delete did not reach the original session")
			}
			if change == "replace" {
				queue.Start(client)
				if _, generation, ok := queue.Session(client.ID); !ok || generation == view.State.SessionID {
					t.Fatal("client was not replaced before the acknowledgement")
				}
			}
			close(acknowledge)
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("acknowledged delete: %v", err)
				}
			case <-ctx.Done():
				t.Fatal("acknowledged delete did not return")
			}
			waitActivityQueue(ctx, t, queue, func(view ClientQueue) bool { return view.State.Status == Connected && len(view.Items) == 0 })
			var blocks int
			var origin string
			if err := store.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM release_blocklist WHERE movie_id=$1), data::jsonb->>'origin' FROM history WHERE event='download_failed' AND download_id=$2`, movieID, item.ID).Scan(&blocks, &origin); err != nil || blocks != 1 || origin != "armadarr" {
				t.Fatalf("blocks=%d, origin=%q, err=%v", blocks, origin, err)
			}
		})
	}
}

func TestStoppedDeletedClientClearsActivityIssues(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	store := newQueueTestStore(t)
	client := createActivityClient(t, store)
	tracker := activity.NewStore(store.pool)
	queue := runActivityQueue(t, store, tracker, queueSession{poll: func(context.Context) ([]Item, error) {
		return []Item{{ID: "ambiguous", Category: "films"}}, nil
	}}, func() activity.Identify {
		return func(context.Context, activity.Item, bool, bool) (activity.Identification, error) {
			return activity.Identification{Ambiguous: true}, nil
		}
	})
	waitActivityQueue(ctx, t, queue, func(view ClientQueue) bool { return view.State.Status == Connected })
	count := func(want int) {
		t.Helper()
		var got int
		if err := store.pool.QueryRow(ctx, `SELECT count(*) FROM issues WHERE source='downloads.activity' AND reason='ambiguous_download'`).Scan(&got); err != nil || got != want {
			t.Fatalf("issues=%d, err=%v; want %d", got, err, want)
		}
	}
	count(1)
	if err := store.Delete(ctx, client.ID); err != nil {
		t.Fatal(err)
	}
	queue.Stop(client.ID)
	count(0)
	if tracker.Present(client.ID, "ambiguous") {
		t.Fatal("stopped client retained queue presence")
	}
}

func TestSlowPollDoesNotBlockOtherClient(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	store := newQueueTestStore(t)
	slow := createActivityClient(t, store)
	started := make(chan struct{})
	queue := NewQueue(store, []Driver{queueDriver{open: func(settings, _ json.RawMessage) (Session, error) {
		if string(settings) == string(slow.Settings) {
			return queueSession{poll: func(ctx context.Context) ([]Item, error) { close(started); <-ctx.Done(); return nil, ctx.Err() }}, nil
		}
		return queueSession{poll: func(context.Context) ([]Item, error) { return nil, nil }, delete: func(context.Context, []string, bool) error { return nil }}, nil
	}}}, nil)
	queue.SetActivity(activity.NewStore(store.pool), nil)
	queueCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- queue.Run(queueCtx) }()
	defer func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("slow poll did not start")
	}
	fast, err := store.Create(ctx, Client{Name: "Fast", Kind: KindQbittorrent, Settings: json.RawMessage("{}"), Enabled: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	queue.Start(fast)
	view := waitActivityQueue(ctx, t, queue, func(v ClientQueue) bool { return v.ClientID == fast.ID && v.State.Status == Connected })
	if err := queue.Delete(ctx, fast.ID, view.State.SessionID, []string{"x"}, false); err != nil {
		t.Fatal(err)
	}
}

func TestQueuePollLoadsMatcherOnlyWhenNeeded(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	store := newQueueTestStore(t)
	client := createActivityClient(t, store)
	gate := activity.NewStore(store.pool)
	var loads, matches atomic.Int32
	poll := 0
	queue := runActivityQueue(t, store, gate, queueSession{poll: func(context.Context) ([]Item, error) {
		poll++
		if poll == 1 {
			return []Item{{ID: "manual", Category: "manual"}, {ID: "unset"}}, nil
		}
		return []Item{{ID: "candidate-a", Category: "films"}, {ID: "candidate-b", Category: "films"}}, nil
	}}, func() activity.Identify {
		loads.Add(1)
		return func(context.Context, activity.Item, bool, bool) (activity.Identification, error) {
			matches.Add(1)
			return activity.Identification{}, nil
		}
	})
	waitActivityQueue(ctx, t, queue, func(view ClientQueue) bool {
		return view.ClientID == client.ID && view.State.Status == Connected && len(view.Items) == 2 && view.Items[0].ID == "manual"
	})
	if loads.Load() != 0 {
		t.Fatal("out-of-category or uncategorized items loaded the matcher")
	}
	waitActivityQueue(ctx, t, queue, func(view ClientQueue) bool {
		return len(view.Items) == 2 && view.Items[0].ID == "candidate-a"
	})
	if got, tested := loads.Load(), matches.Load(); got != 1 || tested != 2 {
		t.Fatalf("matcher loads = %d, candidate matches = %d; want one shared load for both items", got, tested)
	}
}
