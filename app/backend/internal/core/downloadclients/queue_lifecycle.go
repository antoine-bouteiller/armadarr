package downloadclients

import (
	"context"
	"log/slog"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
)

// DeleteClient removes the stored configuration after in-flight activity has recorded its outcome.
func (q *Queue) DeleteClient(ctx context.Context, id int32) error {
	q.lifecycle.Lock()
	defer q.lifecycle.Unlock()

	remove := func(locked *activity.Locked) error {
		if locked != nil {
			if err := locked.FlushDeletes(ctx); err != nil {
				return err
			}
		}
		if err := q.store.Delete(ctx, id); err != nil {
			return err
		}
		if locked != nil {
			locked.ForgetAttempt()
		}
		// Retire the session before releasing the gate: neither a waiting action nor
		// a waiting poll may use a session whose activity links have been cascaded.
		q.removeClient(id)
		return nil
	}
	// Actions and polls take the activity gate before mu and never take lifecycle.
	// Release the gate before joining the poll task, which may be waiting for it.
	var err error
	if q.activity != nil {
		err = q.activity.WithClient(ctx, id, remove)
	} else {
		err = remove(nil)
	}
	if err != nil {
		return err
	}
	q.stop(id)
	return nil
}

// Stop cancels the client's poller, waits for it to finish, and removes its view from the queue.
func (q *Queue) Stop(id int32) {
	q.lifecycle.Lock()
	defer q.lifecycle.Unlock()
	q.stop(id)
}

// stop runs with lifecycle held, never while holding the activity gate or mu.
func (q *Queue) stop(id int32) {
	if q.group != nil {
		q.group.Stop(id)
	}
	// A committed disable or delete can arrive after Run has stopped.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	q.reconcileIssues(ctx, id, nil)
	cancel()
	q.removeClient(id)
	if q.activity != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := q.activity.WithClient(ctx, id, func(locked *activity.Locked) error {
			return locked.Clear(ctx)
		}); err != nil {
			slog.Error("stopped client activity not cleared", "client", id, "error", err)
		}
	}
}

func (q *Queue) removeClient(id int32) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, ok := q.clients[id]; ok {
		delete(q.clients, id)
		q.publish(ClientRemoved{ClientID: id})
	}
}
