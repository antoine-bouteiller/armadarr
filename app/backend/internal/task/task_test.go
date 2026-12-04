package task_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/task"
)

func TestRunSurvivesErrorAndPanicAndStopsOnCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		start := time.Now()
		var offsets []time.Duration
		done := make(chan struct{})
		go func() {
			defer close(done)
			task.Run(ctx, task.Task{
				Name:  "flaky",
				Every: 10 * time.Second,
				Run: func(context.Context) error {
					offsets = append(offsets, time.Since(start))
					switch len(offsets) {
					case 1:
						return errors.New("boom")
					case 2:
						panic("bang")
					}
					return nil
				},
			})
		}()

		time.Sleep(25 * time.Second)
		cancel()
		<-done

		want := []time.Duration{0, 10 * time.Second, 20 * time.Second}
		if len(offsets) != len(want) {
			t.Fatalf("calls = %v, want %v", offsets, want)
		}
		for i := range want {
			if offsets[i] != want[i] {
				t.Fatalf("calls = %v, want %v", offsets, want)
			}
		}
	})
}

func TestRunDoesNotCallWhenContextIsDone(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	task.Run(ctx, task.Task{Every: time.Second, Run: func(context.Context) error {
		t.Error("called")
		return nil
	}})
}

func TestRunWaitsBackoffAfterFailureAndEveryAfterSuccess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		start := time.Now()
		var offsets []time.Duration
		done := make(chan struct{})
		go func() {
			defer close(done)
			task.Run(ctx, task.Task{
				Every: 10 * time.Second,
				Backoff: func(failures int) time.Duration {
					return time.Duration(failures) * time.Second
				},
				Run: func(context.Context) error {
					offsets = append(offsets, time.Since(start))
					if len(offsets) == 3 {
						return nil
					}
					return errors.New("fail")
				},
			})
		}()

		time.Sleep(14*time.Second + time.Second/2)
		cancel()
		<-done

		want := []time.Duration{0, time.Second, 3 * time.Second, 13 * time.Second, 14 * time.Second}
		if len(offsets) != len(want) {
			t.Fatalf("calls = %v, want %v", offsets, want)
		}
		for i := range want {
			if offsets[i] != want[i] {
				t.Fatalf("calls = %v, want %v", offsets, want)
			}
		}
	})
}

func TestRunLogsFailuresButNotCallEndedByCancellation(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		calls := 0
		done := make(chan struct{})
		go func() {
			defer close(done)
			task.Run(ctx, task.Task{Name: "poller", Every: time.Second, Run: func(ctx context.Context) error {
				calls++
				if calls == 1 {
					return errors.New("boom")
				}
				<-ctx.Done()
				return ctx.Err()
			}})
		}()

		time.Sleep(2 * time.Second)
		cancel()
		<-done
	})

	if got := strings.Count(logs.String(), "task failed"); got != 1 {
		t.Fatalf("logged %d failures, want only the error before cancellation:\n%s", got, logs.String())
	}
}

func TestRunPanicsOnNonPositiveWait(t *testing.T) {
	for name, job := range map[string]task.Task{
		"every": {Run: func(context.Context) error { return nil }},
		"backoff": {
			Every:   time.Hour,
			Backoff: func(int) time.Duration { return 0 },
			Run:     func(context.Context) error { return errors.New("fail") },
		},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("Run returned, want a panic")
				}
			}()
			task.Run(t.Context(), job)
		})
	}
}

func blocking(started chan<- string, returned *sync.Map, name string) task.Task {
	return task.Task{
		Name:  name,
		Every: time.Hour,
		Run: func(ctx context.Context) error {
			started <- name
			<-ctx.Done()
			returned.Store(name, true)
			return nil
		},
	}
}

func TestGroupStartReplacesRunningTaskAfterItReturned(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		group := task.NewGroup[string](ctx)
		started := make(chan string, 2)
		var returned sync.Map

		group.Start("k", blocking(started, &returned, "old"))
		<-started
		group.Start("k", task.Task{Every: time.Hour, Run: func(ctx context.Context) error {
			if _, ok := returned.Load("old"); !ok {
				t.Error("new task called before old one returned")
			}
			started <- "new"
			<-ctx.Done()
			return nil
		}})
		if got := <-started; got != "new" {
			t.Fatalf("started %q, want new", got)
		}
		cancel()
		group.Wait()
	})
}

func TestGroupStopCancelsAndWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		group := task.NewGroup[int](ctx)
		started := make(chan string, 1)
		var returned sync.Map

		group.Start(1, blocking(started, &returned, "a"))
		<-started
		group.Stop(1)
		if _, ok := returned.Load("a"); !ok {
			t.Fatal("Stop returned before the task returned")
		}
		group.Stop(1)
		cancel()
		group.Wait()
	})
}

func TestGroupWaitReturnsOnlyAfterContextCancelledAndTasksReturned(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		group := task.NewGroup[string](ctx)
		started := make(chan string, 1)
		release := make(chan struct{})
		group.Start("k", task.Task{Every: time.Hour, Run: func(ctx context.Context) error {
			started <- "k"
			<-ctx.Done()
			<-release
			return nil
		}})
		<-started

		waited := make(chan struct{})
		go func() {
			group.Wait()
			close(waited)
		}()
		synctest.Wait()
		select {
		case <-waited:
			t.Fatal("Wait returned before context was cancelled")
		default:
		}

		cancel()
		synctest.Wait()
		select {
		case <-waited:
			t.Fatal("Wait returned before the task returned")
		default:
		}

		close(release)
		<-waited
	})
}

func TestGroupRunsDifferentKeysIndependently(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		group := task.NewGroup[string](ctx)
		started := make(chan string, 2)
		var returned sync.Map

		group.Start("a", blocking(started, &returned, "a"))
		group.Start("b", blocking(started, &returned, "b"))
		<-started
		<-started
		group.Stop("a")
		if _, ok := returned.Load("b"); ok {
			t.Fatal("stopping a stopped b")
		}
		cancel()
		group.Wait()
		if _, ok := returned.Load("b"); !ok {
			t.Fatal("b did not return")
		}
	})
}
