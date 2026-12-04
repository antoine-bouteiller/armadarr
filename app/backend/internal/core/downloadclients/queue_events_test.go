package downloadclients

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"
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
		if len(snapshot) != 1 || snapshot[0].ClientID != client.ID || !slices.Equal(snapshot[0].Items, []Item{first, second}) {
			t.Fatalf("initial snapshot = %+v, want items %+v", snapshot, []Item{first, second})
		}

		time.Sleep(2 * time.Second)
		synctest.Wait()
		changed, ok := nextQueueEvent(t, events).(ItemsChanged)
		if !ok || changed.ClientID != client.ID || !slices.Equal(changed.Upserted, []Item{updated}) || len(changed.Removed) != 0 {
			t.Fatalf("changed poll: got %+v, want only %+v upserted", changed, updated)
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		select {
		case event := <-events:
			t.Fatalf("reordering items published an event: %+v", event)
		default:
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		changed, ok = nextQueueEvent(t, events).(ItemsChanged)
		if !ok || changed.ClientID != client.ID || len(changed.Upserted) != 0 || !slices.Equal(changed.Removed, []string{second.ID}) {
			t.Fatalf("removed item: got %+v, want only %s removed", changed, second.ID)
		}
		assertClientQueue(t, queue, client.ID, ClientState{Status: Connected, SessionID: snapshot[0].State.SessionID}, updated)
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
		for step := int64(1); step <= 257; step++ {
			time.Sleep(2 * time.Second)
			synctest.Wait()
			want := Item{ID: "x", DownloadSpeed: step + 1}
			change, ok := nextQueueEvent(t, current).(ItemsChanged)
			if !ok || change.ClientID != client.ID || !slices.Equal(change.Upserted, []Item{want}) {
				t.Fatalf("event %d for current subscriber = %+v, want %+v", step, change, want)
			}
			if step == 1 {
				_, atCapacity = queue.Subscribe(t.Context())
			}
		}
		for i := int64(2); i <= 257; i++ {
			want := Item{ID: "x", DownloadSpeed: i + 1}
			change, ok := nextQueueEvent(t, atCapacity).(ItemsChanged)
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
