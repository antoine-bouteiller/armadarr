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

// Run runs task until ctx is done. It panics when a wait is not positive, as time.NewTicker does.
func Run(ctx context.Context, task Task) {
	failures := 0
	for ctx.Err() == nil {
		wait := task.Every
		err := call(ctx, task)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			failures++
			slog.ErrorContext(ctx, "task failed", "task", task.Name, "failures", failures, "error", err)
			if task.Backoff != nil {
				wait = task.Backoff(failures)
			}
		default:
			failures = 0
		}
		if wait <= 0 {
			panic(fmt.Sprintf("task %q: non-positive wait %v", task.Name, wait))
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

func call(ctx context.Context, task Task) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return task.Run(ctx)
}
