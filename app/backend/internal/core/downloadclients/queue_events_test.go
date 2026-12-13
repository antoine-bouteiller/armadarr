package downloadclients

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
)

func TestQueuePublishesOnlyPollChangesAfterSnapshot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first := Item{ID: "a", Progress: 0.2}
		second := Item{ID: "b", Progress: 0.5}
		updated := first
		updated.Progress = 0.4
		polls := [][]Item{{first, second}, {updated, second}, {second, updated}, {updated}}
		calls := 0
		queue, client := runQueue(t, queueSession{poll: func(context.Context) ([]Item, error) {
			items := polls[calls]
			calls++
			return items, nil
		}})
		snapshot, events := queue.Subscribe(t.Context())
		if len(snapshot.Queues) != 1 || snapshot.Queues[0].ClientID != client.ID || !slices.Equal(snapshot.Queues[0].Items, []Item{first, second}) {
			t.Fatalf("initial snapshot = %+v, want items %+v", snapshot, []Item{first, second})
		}

		time.Sleep(2 * time.Second)
		synctest.Wait()
		changed, ok := nextQueueChange(t, events).(ItemsChanged)
		if !ok || changed.ClientID != client.ID || !slices.Equal(changed.Upserted, []Item{updated}) || len(changed.Removed) != 0 {
			t.Fatalf("changed poll: got %+v, want only %+v upserted", changed, updated)
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		assertNoQueueChanges(t, events)
		time.Sleep(2 * time.Second)
		synctest.Wait()
		changed, ok = nextQueueChange(t, events).(ItemsChanged)
		if !ok || changed.ClientID != client.ID || len(changed.Upserted) != 0 || !slices.Equal(changed.Removed, []string{second.ID}) {
			t.Fatalf("removed item: got %+v, want only %s removed", changed, second.ID)
		}
		assertClientQueue(t, queue, client.ID, ClientState{Status: Connected, SessionID: snapshot.Queues[0].State.SessionID}, updated)
	})
}

func TestQueuePublishesLinkChangesThatLeavePredictionAndImportedUntouched(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		linked := func(effective []int32, at time.Time) Item {
			return Item{ID: "a", Link: &activity.Link{
				Media: activity.Media{SeriesID: 7, EpisodeIDs: []int32{1, 2, 3}}, Origin: "grab",
				EffectiveEpisodeIDs: effective, LinkedAt: at,
			}}
		}
		generation := time.Unix(1000, 0)
		first := linked([]int32{1, 2, 3}, generation)
		narrowed := linked([]int32{1, 2}, generation)
		relinked := linked([]int32{1, 2}, generation.Add(time.Minute))
		polls := [][]Item{
			{first},
			{linked([]int32{1, 2, 3}, generation)}, // equal values behind new pointers and slices
			{narrowed},
			{linked([]int32{1, 2}, generation)},
			{linked([]int32{1, 2}, generation.Add(time.Minute))},
			{relinked},
		}
		calls := 0
		queue, client := runQueue(t, queueSession{poll: func(context.Context) ([]Item, error) {
			items := polls[calls]
			calls++
			return items, nil
		}})
		_, events := queue.Subscribe(t.Context())

		for _, tc := range []struct {
			name string
			want *Item // nil: nothing published
		}{
			{"equal link", nil},
			{"narrowed effective coverage", &narrowed},
			{"equal link", nil},
			{"new generation", &relinked},
			{"equal link", nil},
		} {
			time.Sleep(2 * time.Second)
			synctest.Wait()
			if tc.want == nil {
				assertNoQueueChanges(t, events)
				continue
			}
			changed, ok := nextQueueChange(t, events).(ItemsChanged)
			if !ok || changed.ClientID != client.ID || len(changed.Removed) != 0 || len(changed.Upserted) != 1 {
				t.Fatalf("%s: got %+v, want one upserted item", tc.name, changed)
			}
			got, want := changed.Upserted[0].Link, tc.want.Link
			if got == nil || !slices.Equal(got.EffectiveEpisodeIDs, want.EffectiveEpisodeIDs) || !got.LinkedAt.Equal(want.LinkedAt) {
				t.Fatalf("%s: upserted link = %+v, want %+v", tc.name, got, want)
			}
		}
	})
}

func TestQueueSnapshotDoesNotAliasEffectiveCoverage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		queue, _ := runQueue(t, queueSession{poll: func(context.Context) ([]Item, error) {
			return []Item{{ID: "a", Link: &activity.Link{EffectiveEpisodeIDs: []int32{1, 2}}}}, nil
		}})
		queue.Snapshot()[0].Items[0].Link.EffectiveEpisodeIDs[0] = 99
		if got := queue.Snapshot()[0].Items[0].Link.EffectiveEpisodeIDs; !slices.Equal(got, []int32{1, 2}) {
			t.Fatalf("effective coverage after a caller edit = %v, want [1 2]", got)
		}
	})
}

func TestQueueResyncsSlowSubscriber(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		poll := int64(0)
		queue, client := runQueue(t, queueSession{poll: func(context.Context) ([]Item, error) {
			poll++
			return []Item{{ID: "x", DownloadSpeed: poll}}, nil
		}})
		_, slow := queue.Subscribe(t.Context())
		_, current := queue.Subscribe(t.Context())
		var atCapacity <-chan Event
		// Each tick publishes an item change and a speed sample. The slow subscriber
		// fills at 128 ticks; the one started a tick later fills without overflowing.
		for step := int64(1); step <= 129; step++ {
			time.Sleep(2 * time.Second)
			synctest.Wait()
			want := Item{ID: "x", DownloadSpeed: step + 1}
			change, ok := nextQueueChange(t, current).(ItemsChanged)
			if !ok || change.ClientID != client.ID || !slices.Equal(change.Upserted, []Item{want}) {
				t.Fatalf("event %d for current subscriber = %+v, want %+v", step, change, want)
			}
			if step == 1 {
				_, atCapacity = queue.Subscribe(t.Context())
			}
		}
		for i := int64(2); i <= 129; i++ {
			want := Item{ID: "x", DownloadSpeed: i + 1}
			change, ok := nextQueueChange(t, atCapacity).(ItemsChanged)
			if !ok || change.ClientID != client.ID || !slices.Equal(change.Upserted, []Item{want}) {
				t.Fatalf("buffered event %d = %+v, want %+v", i, change, want)
			}
		}
		if event := nextQueueEvent(t, slow); event != (Resync{}) {
			t.Fatalf("first event for slow subscriber = %+v, want Resync", event)
		}
		assertEventsClosed(t, slow)
	})
}

func TestQueueClosesSubscriptionsOnCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q, _ := runQueue(t, queueSession{poll: func(context.Context) ([]Item, error) { return nil, nil }})
		watchCtx, cancel := context.WithCancel(t.Context())
		defer cancel()
		_, events := q.Subscribe(watchCtx)
		cancel()
		synctest.Wait()
		assertEventsClosed(t, events)
	})
}

func nextQueueEvent(t *testing.T, events <-chan Event) Event {
	t.Helper()
	select {
	case event, ok := <-events:
		if ok {
			return event
		}
	default:
	}
	t.Fatal("expected a queue event")
	return nil
}

func nextQueueChange(t *testing.T, events <-chan Event) Event {
	t.Helper()
	for {
		event := nextQueueEvent(t, events)
		if _, sampled := event.(SpeedSampled); !sampled {
			return event
		}
	}
}

func assertNoQueueChanges(t *testing.T, events <-chan Event) {
	t.Helper()
	for {
		select {
		case event := <-events:
			if _, sampled := event.(SpeedSampled); !sampled {
				t.Fatalf("unexpected queue change: %+v", event)
			}
		default:
			return
		}
	}
}

func assertEventsClosed(t *testing.T, events <-chan Event) {
	t.Helper()
	select {
	case event, ok := <-events:
		if ok {
			t.Fatalf("wanted closed subscription, got %+v", event)
		}
	default:
		t.Fatal("subscription is still open")
	}
}
