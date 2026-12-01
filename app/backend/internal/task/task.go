// Package task runs recurring background tasks.
package task

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

// Task is a recurring unit of background work.
type Task struct {
	Name    string
	Every   time.Duration                    // wait after a successful run
	Backoff func(failures int) time.Duration // wait after the nth consecutive failure; nil means Every
	Run     func(ctx context.Context) error
}

// Run runs t until ctx is done. It panics when a wait is not positive, as time.NewTicker does.
func Run(ctx context.Context, t Task) {
	failures := 0
	for ctx.Err() == nil {
		wait := t.Every
		err := call(ctx, t)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			failures++
			slog.ErrorContext(ctx, "task failed", "task", t.Name, "failures", failures, "error", err)
			if t.Backoff != nil {
				wait = t.Backoff(failures)
			}
		default:
			failures = 0
		}
		if wait <= 0 {
			panic(fmt.Sprintf("task %q: non-positive wait %v", t.Name, wait))
		}

		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func call(ctx context.Context, t Task) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return t.Run(ctx)
}
