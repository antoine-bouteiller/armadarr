package importing

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
)

type workKey struct {
	clientID int32
	session  uuid.UUID
	item     string
}

func (w itemWork) key() workKey { return workKey{w.clientID, w.session, w.item.ID} }
func eligible(item downloadclients.Item) bool {
	return item.Status == downloadclients.Completed && item.Link != nil && !item.Link.Pending
}

type scheduled struct {
	work     itemWork
	due      time.Time
	backoff  time.Duration
	retryIDs map[int32]bool
}
type schedule map[workKey]*scheduled

func (q schedule) observe(views []downloadclients.ClientQueue, now time.Time) {
	seen := make(map[workKey]bool)
	for _, view := range views {
		if view.State.Status != downloadclients.Connected {
			continue
		}
		for _, item := range view.Items {
			if !eligible(item) {
				continue
			}
			work := itemWork{view.ClientID, view.State.SessionID, item}
			key := work.key()
			seen[key] = true
			prev := q[key]
			if prev == nil || !prev.work.item.Link.LinkedAt.Equal(item.Link.LinkedAt) {
				q[key] = &scheduled{work: work, due: now}
			} else {
				prev.work = work
			}
		}
	}
	for key := range q {
		if !seen[key] {
			delete(q, key)
		}
	}
}

func (q schedule) next() *scheduled {
	var first *scheduled
	for _, p := range q {
		if !p.due.IsZero() && (first == nil || p.due.Before(first.due)) {
			first = p
		}
	}
	return first
}

type completion struct {
	scheduled *scheduled
	err       error
	remaining map[int32]bool
}

// Run watches the initial queue, reconnects and operator requests. Only transient failures back off.
func (s *Service) Run(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	pending := schedule{}
	snapshot, events := s.queue.Subscribe(ctx)
	pending.observe(snapshot.Queues, time.Now())
	done := make(chan completion, 1)
	busy := false
	defer func() {
		cancel()
		if busy {
			<-done
		}
	}()
	for ctx.Err() == nil {
		var wake <-chan time.Time
		var timer *time.Timer
		if next := pending.next(); next != nil && !busy {
			if wait := time.Until(next.due); wait > 0 {
				timer = time.NewTimer(wait)
				wake = timer.C
			} else {
				work, ids := next.work, next.retryIDs
				next.due = time.Time{}
				next.retryIDs = nil
				busy = true
				go func() { err := s.process(ctx, work, ids); done <- completion{next, err, ids} }()
			}
		}
		select {
		case <-ctx.Done():
		case <-wake:
		case event, ok := <-events:
			if !ok {
				if timer != nil {
					timer.Stop()
				}
				return
			}
			if _, sampled := event.(downloadclients.SpeedSampled); sampled {
				break // speed samples do not change import work
			}
			var views []downloadclients.ClientQueue
			if _, resync := event.(downloadclients.Resync); resync {
				snapshot, events = s.queue.Subscribe(ctx)
				views = snapshot.Queues
			} else {
				if state, changed := event.(downloadclients.ClientStateChanged); changed && state.State.Status != downloadclients.Connected {
					for key := range pending {
						if key.clientID == state.ClientID {
							delete(pending, key)
						}
					}
				}
				views = s.queue.Snapshot()
			}
			pending.observe(views, time.Now())
		case req := <-s.requests:
			pending.observe(s.queue.Snapshot(), time.Now())
			entry := pending[req.work.key()]
			accepted := entry != nil && entry.work.item.Link.LinkedAt.Equal(req.work.item.Link.LinkedAt)
			if accepted {
				entry.due = time.Now()
				if req.retryID != 0 {
					if entry.retryIDs == nil {
						entry.retryIDs = map[int32]bool{}
					}
					entry.retryIDs[req.retryID] = true
				}
			}
			req.accepted <- accepted
		case result := <-done:
			busy = false
			entry := result.scheduled
			if pending[entry.work.key()] == entry {
				if result.err == nil {
					entry.backoff = 0
				} else if ctx.Err() == nil {
					entry.backoff = min(time.Minute, max(time.Second, 2*entry.backoff))
					if entry.due.IsZero() {
						entry.due = time.Now().Add(entry.backoff)
					}
					if len(result.remaining) > 0 {
						if entry.retryIDs == nil {
							entry.retryIDs = map[int32]bool{}
						}
						for id := range result.remaining {
							entry.retryIDs[id] = true
						}
					}
					if !errors.Is(result.err, activity.ErrConflict) {
						slog.DebugContext(ctx, "download inspection deferred", "client", entry.work.clientID, "error", result.err)
					}
				}
			}
		}
		if timer != nil {
			timer.Stop()
		}
	}
}
