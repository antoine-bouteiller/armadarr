package downloadclients

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
)

type cleanupSession struct {
	queueSession
	live func() []Item
}

func (s cleanupSession) LiveItems(context.Context, []string) ([]Item, error) { return s.live(), nil }

func TestQueueCleansUpOnlyAfterFiveStalledObservations(t *testing.T) {
	ctx := t.Context()
	store := newQueueTestStore(t)
	client := createActivityClient(t, store)
	movie := createActivityMovie(t, store)
	tracker := activity.NewStore(store.pool)
	queue := NewQueue(store, nil, nil)
	queue.SetActivity(tracker, func() activity.Identify {
		return func(context.Context, activity.Item, bool, bool) (activity.Identification, error) {
			return activity.Identification{Media: activity.Media{MovieID: movie}}, nil
		}
	})
	target := Item{ID: "stall", Name: "The tracked movie", Category: "films", Status: Stalled}
	items := []Item{target, {ID: "unlinked", Name: "Personal torrent", Status: Stalled}, {ID: "seed", Name: "Seeding", Category: "films", Status: Completed}}
	var calls int
	var refuse, offline bool
	session := queueSession{poll: func(context.Context) ([]Item, error) {
		if offline {
			return nil, errors.New("offline")
		}
		return items, nil
	}, delete: func(_ context.Context, ids []string, files bool) error {
		calls++
		if !slices.Equal(ids, []string{target.ID}) || !files {
			t.Fatalf("delete(%v, files=%v), want only the stalled torrent and its data", ids, files)
		}
		if refuse {
			return errors.New("refused")
		}
		items = slices.DeleteFunc(items, func(item Item) bool { return slices.Contains(ids, item.ID) })
		return nil
	}}
	var recovered bool
	liveSession := cleanupSession{queueSession: session, live: func() []Item {
		if recovered {
			live := slices.Clone(items)
			live[0].Status = Completed
			return live
		}
		return items
	}}
	id := uuid.New()
	poller := &clientPoller{config: client, session: liveSession, state: ClientState{SessionID: id}}
	queue.clients[client.ID] = poller
	var minute int
	queue.now = func() time.Time { return time.Unix(0, 0).Add(time.Duration(minute) * time.Minute) }
	poll := func(at int) {
		t.Helper()
		minute = at
		if err := queue.poll(ctx, client, poller, liveSession, id); (err != nil) != offline {
			t.Fatalf("poll at %d: %v", at, err)
		}
	}
	for _, at := range []int{0, 1, 2, 3, 4, 10, 20, 30} {
		poll(at)
	}
	offline = true
	poll(40)
	offline = false
	items[0].Status, items[0].ETA = Downloading, time.Minute
	poll(50)
	if calls != 0 {
		t.Fatalf("removed a torrent before its fifth strike: %d calls", calls)
	}
	items[0].ETA = 0
	refuse = true
	poll(60)
	if calls != 1 {
		t.Fatalf("delete calls after five stalled samples = %d, want 1", calls)
	}
	blocked := func(want bool) {
		t.Helper()
		got, err := tracker.Blocked(ctx, activity.Media{MovieID: movie}, target.Name, 0, target.ID)
		if err != nil || got != want {
			t.Fatalf("blocklisted = %v, %v; want %v", got, err, want)
		}
	}
	blocked(false)
	refuse = false
	items[0].Status = Paused
	poll(70)
	if calls != 1 {
		t.Fatal("retried deletion of a paused torrent")
	}
	items[0].Status = Stalled
	recovered = true
	poll(80)
	if calls != 1 {
		t.Fatal("deleted a torrent that had completed at the client before dispatch")
	}
	blocked(false)
	recovered = false
	poll(90)
	poll(100)
	if calls != 2 {
		t.Fatalf("delete calls after retry = %d, want 2", calls)
	}
	blocked(true)
	var origin string
	if err := store.pool.QueryRow(ctx, `SELECT data::jsonb->>'origin' FROM history WHERE event='download_failed' AND download_id=$1`, target.ID).Scan(&origin); err != nil || origin != "stall_cleanup" {
		t.Fatalf("removal origin = %q, error = %v", origin, err)
	}
}

func TestStallStrikesDoNotTransferToReappearingOrReattributedDownloads(t *testing.T) {
	link := &activity.Link{Media: activity.Media{MovieID: 1}}
	var items []Item
	for _, id := range []string{"stable", "unlinked", "imported", "replaced", "reattributed", "absent"} {
		items = append(items, Item{ID: id, Name: id, Status: Stalled, Link: link})
	}
	var cleanup stallCleanup
	start := time.Now()
	for _, minutes := range []int{0, 10, 20, 30} {
		cleanup.candidates(start.Add(time.Duration(minutes)*time.Minute), items)
	}
	changed := slices.Clone(items[:len(items)-1])
	changed[1].Link = nil
	changed[2].Link = &activity.Link{Media: link.Media, Imported: true}
	changed[3].AddedAt = start
	changed[4].Link = &activity.Link{Media: activity.Media{MovieID: 2}}
	cleanup.candidates(start.Add(31*time.Minute), changed)
	if due := cleanup.candidates(start.Add(40*time.Minute), items); !slices.Equal(slices.Sorted(maps.Keys(due)), []string{"stable"}) {
		t.Fatalf("fifth sample candidates = %v, want only the uninterrupted torrent", slices.Sorted(maps.Keys(due)))
	}
}
