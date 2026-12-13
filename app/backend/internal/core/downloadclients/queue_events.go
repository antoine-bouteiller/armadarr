package downloadclients

import (
	"context"
	"slices"

	"github.com/google/uuid"
)

// ConnectionStatus describes a client's last connection attempt.
type ConnectionStatus int

// Queue connection statuses.
const (
	Connecting ConnectionStatus = iota + 1
	Connected
	ConnectionUnreachable
)

// ClientState reports the poller session, connection status and any connection error.
type ClientState struct {
	Status    ConnectionStatus
	Error     string
	SessionID uuid.UUID // zero if no session was opened
}

// ClientQueue is the latest known state and items for one enabled client.
type ClientQueue struct {
	ClientID int32
	State    ClientState
	Items    []Item
}

// QueueSnapshot is the initial view and recent speed samples for a subscription.
type QueueSnapshot struct {
	Queues       []ClientQueue
	SpeedHistory []int64 // bytes per second, oldest first
}

// Event is one of ItemsChanged, ClientStateChanged, ClientRemoved, SpeedSampled or Resync.
type Event interface{ isEvent() }

// ItemsChanged contains only upserts and removals since the previous successful poll.
type ItemsChanged struct {
	ClientID int32
	Upserted []Item
	Removed  []string
}

// ClientStateChanged reports a change in the client state.
type ClientStateChanged struct {
	ClientID int32
	State    ClientState
}

// ClientRemoved reports that a disabled or deleted client no longer has a queue view.
type ClientRemoved struct{ ClientID int32 }

// SpeedSampled reports the total download speed of the connected clients.
type SpeedSampled struct{ BytesPerSecond int64 }

// Resync tells a slow subscriber to subscribe again for a fresh snapshot.
type Resync struct{}

func (ItemsChanged) isEvent()       {}
func (ClientStateChanged) isEvent() {}
func (ClientRemoved) isEvent()      {}
func (SpeedSampled) isEvent()       {}
func (Resync) isEvent()             {}

// Subscribe atomically returns the snapshot and a stream of events after it. The channel closes
// after Resync, when ctx is done, or when the queue shuts down.
func (q *Queue) Subscribe(ctx context.Context) (QueueSnapshot, <-chan Event) {
	q.mu.Lock()
	defer q.mu.Unlock()
	events := make(chan Event, 256)
	if q.closed || ctx.Err() != nil {
		close(events)
	} else {
		q.subscribers[events] = context.AfterFunc(ctx, func() {
			q.mu.Lock()
			defer q.mu.Unlock()
			q.unsubscribe(events)
		})
	}
	return QueueSnapshot{Queues: q.snapshot(), SpeedHistory: slices.Clone(q.speedHistory)}, events
}

// publish and unsubscribe are called with mu held. Only publishers send on these channels,
// so a send after observing available space cannot block.
func (q *Queue) publish(event Event) {
	for events := range q.subscribers {
		if len(events) == cap(events) {
			discardEvents(events)
			events <- Resync{}
			q.unsubscribe(events)
			continue
		}
		if change, ok := event.(ItemsChanged); ok {
			change.Upserted = slices.Clone(change.Upserted)
			for i, item := range change.Upserted {
				change.Upserted[i] = item.clone()
			}
			change.Removed = slices.Clone(change.Removed)
			events <- change
		} else {
			events <- event
		}
	}
}

func (q *Queue) unsubscribe(events chan Event) {
	if stop, ok := q.subscribers[events]; ok {
		delete(q.subscribers, events)
		stop()
		close(events)
	}
}

func (q *Queue) closeSubscriptions() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	for events := range q.subscribers {
		discardEvents(events)
		q.unsubscribe(events)
	}
	for _, poller := range q.clients {
		poller.session = nil
	}
}

func discardEvents(events <-chan Event) {
	for {
		select {
		case <-events:
		default:
			return
		}
	}
}
