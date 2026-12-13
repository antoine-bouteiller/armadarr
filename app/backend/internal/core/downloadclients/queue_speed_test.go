package downloadclients

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestQueueKeepsAndPublishesSpeedHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		queue := NewQueue(nil, []Driver{queueDriver{open: func(settings, _ json.RawMessage) (Session, error) {
			return queueSession{poll: func(context.Context) ([]Item, error) {
				switch string(settings) {
				case `"A"`:
					return []Item{{ID: "a1", DownloadSpeed: 1_000_000}, {ID: "a2", DownloadSpeed: 2_000_000}}, nil
				case `"B"`:
					return []Item{{ID: "b", DownloadSpeed: 2_000_000}}, nil
				case `"C"`:
					return []Item{{ID: "c", DownloadSpeed: 9_000_000}}, nil
				default:
					return nil, errors.New("unreachable")
				}
			}}, nil
		}}}, nil)
		clients := []Client{
			{ID: 1, Kind: KindQbittorrent, Enabled: true, Settings: json.RawMessage(`"A"`)},
			{ID: 2, Kind: KindQbittorrent, Enabled: true, Settings: json.RawMessage(`"B"`)},
			{ID: 3, Kind: KindQbittorrent, Enabled: true, Settings: json.RawMessage(`"C"`)},
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go queue.run(ctx, clients)
		<-queue.Ready()
		synctest.Wait()
		unreachable := clients[2]
		unreachable.Settings = json.RawMessage(`"down"`)
		queue.Start(unreachable)
		synctest.Wait()

		watchCtx, stopWatching := context.WithCancel(ctx)
		defer stopWatching()
		initial, existing := queue.Subscribe(watchCtx)
		if len(initial.SpeedHistory) != 0 {
			t.Fatalf("initial history = %v; want no samples before first tick", initial.SpeedHistory)
		}
		if len(initial.Queues) != 3 {
			t.Fatalf("initial queues = %v; want three clients", initial.Queues)
		}
		if c := initial.Queues[2]; c.State.Status != ConnectionUnreachable || len(c.Items) != 1 || c.Items[0].DownloadSpeed != 9_000_000 {
			t.Fatalf("client C = %+v; want unreachable with last known speed of 9 MB/s", c)
		}
		// C starts backing off, but each two-second tick still produces a total.
		for range 3 {
			time.Sleep(2*time.Second - time.Nanosecond)
			select {
			case event := <-existing:
				t.Fatalf("before the tick: unexpected event %+v", event)
			default:
			}
			time.Sleep(time.Nanosecond)
			synctest.Wait()
			if got := nextQueueEvent(t, existing); got != (SpeedSampled{BytesPerSecond: 5_000_000}) {
				t.Fatalf("speed event = %+v; want 5 MB/s", got)
			}
		}
		late, newer := queue.Subscribe(watchCtx)
		if want := []int64{5_000_000, 5_000_000, 5_000_000}; !slices.Equal(late.SpeedHistory, want) {
			t.Fatalf("history at third tick = %v; want %v", late.SpeedHistory, want)
		}
		select {
		case event := <-newer:
			t.Fatalf("snapshot sample repeated in event stream: %+v", event)
		default:
		}
		late.SpeedHistory[2] = -1 // This sample remains in the final history.
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if got := nextQueueEvent(t, newer); got != (SpeedSampled{BytesPerSecond: 5_000_000}) {
			t.Fatalf("first event after snapshot = %+v; want the fourth speed sample", got)
		}
		stopWatching()
		synctest.Wait()
		queue.Stop(clients[0].ID)
		// History keeps filling while no one is watching.
		time.Sleep(57 * 2 * time.Second)
		synctest.Wait()
		last, _ := queue.Subscribe(ctx)
		want := append([]int64{5_000_000, 5_000_000, 5_000_000}, slices.Repeat([]int64{2_000_000}, 57)...)
		if !slices.Equal(last.SpeedHistory, want) {
			t.Fatalf("history at 61st tick = %v; want only the latest 60 samples oldest first", last.SpeedHistory)
		}
	})
}
