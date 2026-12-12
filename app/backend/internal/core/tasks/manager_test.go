package tasks_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

// event is the start or the end of a run, at its offset from the test's beginning.
type event struct {
	name  tasks.TaskName
	start bool
	at    time.Duration
}

// eventLog records the runs of the jobs it makes. Each run takes an hour.
type eventLog struct {
	begin  time.Time
	mu     sync.Mutex
	events []event
}

func (l *eventLog) add(name tasks.TaskName, start bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, event{name, start, time.Since(l.begin)})
}

func (l *eventLog) all() []event {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.events)
}

func (l *eventLog) job(name tasks.TaskName, schedule string) tasks.Job {
	return tasks.Job{Name: name, Schedule: schedule, Run: func(context.Context, *tasks.Report) error {
		l.add(name, true)
		time.Sleep(time.Hour)
		l.add(name, false)
		return nil
	}}
}

// seedRun stores a finished run of job name as an earlier process left it.
func seedRun(t *testing.T, pool *pgxpool.Pool, name tasks.TaskName, finished time.Time) {
	t.Helper()
	_, err := pool.Exec(t.Context(),
		"INSERT INTO task_runs (name, started_at, finished_at, failures) VALUES ($1, $2, $3, 0)",
		string(name), finished.Add(-time.Hour), finished)
	ok(t, err)
}

type runRow struct {
	started, finished time.Time
	failures          int
}

func runRowOf(t *testing.T, pool *pgxpool.Pool, name tasks.TaskName) runRow {
	t.Helper()
	var row runRow
	ok(t, pool.QueryRow(t.Context(), "SELECT started_at, finished_at, failures FROM task_runs WHERE name = $1", string(name)).
		Scan(&row.started, &row.finished, &row.failures))
	return row
}

// runIssues returns the issues in the scope run of source.
func runIssues(t *testing.T, store *tasks.Store, source tasks.IssueSource) []tasks.StoredIssue {
	t.Helper()
	var out []tasks.StoredIssue
	for _, issue := range list(t, store, true) {
		if issue.Source == source && issue.Scope == "run" {
			out = append(out, issue)
		}
	}
	return out
}

// start runs mgr until the returned function cancels it and waits for Run to return.
func start(t *testing.T, mgr *tasks.Manager) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- mgr.Run(ctx) }()
	return sync.OnceFunc(func() {
		cancel()
		ok(t, <-done)
	})
}

func TestJobsRunOneAtATimeAndRequestsGoFirst(t *testing.T) {
	pool := newPool(t)
	synctest.Test(t, func(t *testing.T) {
		begin := time.Now()
		hours := func(h float64) time.Duration { return time.Duration(h * float64(time.Hour)) }
		seedRun(t, pool, "a", begin.Add(-22*time.Hour))
		register := func(log *eventLog) (*tasks.Manager, map[tasks.TaskName]*tasks.Handle) {
			mgr := tasks.NewManager(tasks.NewStore(pool))
			return mgr, map[tasks.TaskName]*tasks.Handle{
				"a": mgr.Register(log.job("a", "0 2 * * *")),
				"b": mgr.Register(log.job("b", "0 */12 * * *")),
				"c": mgr.Register(log.job("c", "0 2 * * *")),
			}
		}
		log := &eventLog{begin: begin}
		mgr, handles := register(log)
		stop := start(t, mgr)
		defer stop()

		time.Sleep(hours(1.5)) // during c's run
		for range 3 {
			handles["b"].Request()
		}
		time.Sleep(time.Hour) // during b's run
		for range 2 {
			handles["b"].Request()
		}
		statuses, err := mgr.List(t.Context())
		ok(t, err)
		type view struct {
			name   tasks.TaskName
			state  tasks.State
			queued bool
		}
		var got []view
		for _, s := range statuses {
			got = append(got, view{s.Name, s.State, s.Queued})
		}
		if want := []view{{"a", tasks.Pending, false}, {"b", tasks.Running, true}, {"c", tasks.Idle, false}}; !slices.Equal(got, want) {
			t.Fatalf("statuses at 2.5 h = %v, want %v", got, want)
		}
		if c := statuses[2]; !c.StartedAt.Equal(begin.Add(hours(1))) || !c.FinishedAt.Equal(begin.Add(hours(2))) ||
			!c.NextAt.Equal(begin.Add(hours(26))) || !statuses[0].NextAt.IsZero() {
			t.Fatalf("status of c = %+v, want its run from 1 h to 2 h and its next run at 26 h", c)
		}

		time.Sleep(hours(2.5))
		synctest.Wait()
		stop()
		want := []event{
			{"b", true, 0},
			{"b", false, hours(1)},
			{"c", true, hours(1)},
			{"c", false, hours(2)},
			{"b", true, hours(2)},
			{"b", false, hours(3)},
			{"b", true, hours(3)},
			{"b", false, hours(4)},
			{"a", true, hours(4)},
			{"a", false, hours(5)},
		}
		if got := log.all(); !slices.Equal(got, want) {
			t.Fatalf("runs = %v, want %v", got, want)
		}

		// A restart at 5 h runs only what is due: b, at 12 h, its first scheduled time after its
		// last run finished at 4 h.
		restarted := &eventLog{begin: begin}
		mgr, _ = register(restarted)
		stop = start(t, mgr)
		defer stop()
		time.Sleep(hours(6.99))
		synctest.Wait()
		if before := restarted.all(); len(before) != 0 {
			t.Fatalf("runs before 12 h after the restart = %v, want none", before)
		}
		time.Sleep(hours(0.51))
		synctest.Wait()
		lateRuns := restarted.all() // b is still running: stopping the manager lets it finish
		stop()
		if want := []event{{"b", true, hours(12)}}; !slices.Equal(lateRuns, want) {
			t.Fatalf("runs by 12.5 h after the restart = %v, want %v", lateRuns, want)
		}
	})
}

func TestEarlierPersistedDueTimeBeatsRegistrationOrder(t *testing.T) {
	pool := newPool(t)
	synctest.Test(t, func(t *testing.T) {
		begin := time.Now()
		seedRun(t, pool, "a", begin.Add(-25*time.Hour))
		seedRun(t, pool, "b", begin.Add(-50*time.Hour))
		log := &eventLog{begin: begin}
		mgr := tasks.NewManager(tasks.NewStore(pool))
		mgr.Register(log.job("a", "0 0 * * *"))
		mgr.Register(log.job("b", "0 0 * * *"))
		defer start(t, mgr)()

		time.Sleep(2 * time.Hour)
		synctest.Wait()
		if got, want := log.all(), []event{{"b", true, 0}, {"b", false, time.Hour}, {"a", true, time.Hour}, {"a", false, 2 * time.Hour}}; !slices.Equal(got, want) {
			t.Fatalf("runs = %v, want earlier due b first: %v", got, want)
		}
	})
}

func TestFailedRunsKeepTheirFailureAndBackOff(t *testing.T) {
	pool := newPool(t)
	synctest.Test(t, func(t *testing.T) {
		begin := time.Now()
		store := tasks.NewStore(pool)
		var mu sync.Mutex
		var starts []time.Duration
		var calls int
		var returned atomic.Bool
		job := tasks.Job{
			Name: "f", Schedule: "0 0 * * *",
			Backoff: func(failures int) time.Duration { return time.Hour << (failures - 1) },
			Run: func(ctx context.Context, _ *tasks.Report) error {
				mu.Lock()
				calls++
				call := calls
				starts = append(starts, time.Since(begin))
				mu.Unlock()
				switch call {
				case 1:
					return fmt.Errorf("run failed: %w", &tasks.Failure{Reason: "r1", Subject: "s1", Message: "m1", Params: map[string]string{"error": "detail"}})
				case 2:
					panic("boom")
				case 3:
					return nil
				}
				<-ctx.Done()
				time.Sleep(time.Minute)
				returned.Store(true)
				return ctx.Err()
			},
		}
		mgr := tasks.NewManager(store)
		handle := mgr.Register(job)
		stop := start(t, mgr)
		defer stop()

		time.Sleep(30 * time.Minute)
		synctest.Wait()
		issues := runIssues(t, store, "f")
		if len(issues) != 1 || issues[0].Subject != "s1" || issues[0].Reason != "r1" || issues[0].Params["error"] != "detail" {
			t.Fatalf("run issues after the failure = %+v, want s1 (r1, m1)", issues)
		}
		if row := runRowOf(t, pool, "f"); row.failures != 1 {
			t.Fatalf("failures after the failure = %d, want 1", row.failures)
		}
		status, err := handle.Status(t.Context())
		ok(t, err)
		if status.State != tasks.Idle || status.Failures != 1 || status.Failure == nil || status.Failure.Subject != "s1" || status.Failure.Params["error"] != "detail" ||
			!status.NextAt.Equal(status.FinishedAt.Add(time.Hour)) {
			t.Fatalf("status after the failure = %+v, want idle, 1 failure, s1 and a next run 1 h after it finished", status)
		}

		stop()
		mgr = tasks.NewManager(store)
		handle = mgr.Register(job)
		beforeRun, err := handle.Status(t.Context())
		ok(t, err)
		if !beforeRun.StartedAt.Equal(status.StartedAt) || !beforeRun.FinishedAt.Equal(status.FinishedAt) ||
			beforeRun.Failures != 1 || beforeRun.Failure == nil || beforeRun.Failure.ID != status.Failure.ID {
			t.Fatalf("status before the restart loads the schedule = %+v, want the recorded failure", beforeRun)
		}
		stop = start(t, mgr)
		defer stop()

		time.Sleep(time.Hour)
		synctest.Wait()
		issues = runIssues(t, store, "f")
		if len(issues) != 1 || issues[0].Subject != "f" || issues[0].Reason != tasks.ReasonUnexpectedError || issues[0].Params["error"] != "panic: boom" {
			t.Fatalf("run issues after the panic = %+v, want f (unexpected_error)", issues)
		}
		if row := runRowOf(t, pool, "f"); row.failures != 2 {
			t.Fatalf("failures after the panic = %d, want 2", row.failures)
		}

		time.Sleep(2 * time.Hour)
		synctest.Wait()
		if issues = runIssues(t, store, "f"); len(issues) != 0 {
			t.Fatalf("run issues after the success = %+v, want none", issues)
		}
		succeeded := runRowOf(t, pool, "f")
		if succeeded.failures != 0 {
			t.Fatalf("failures after the success = %d, want 0", succeeded.failures)
		}
		if status, err = handle.Status(t.Context()); err != nil || status.Failure != nil {
			t.Fatalf("status after the success = %+v, %v; want no failure", status, err)
		}

		handle.Request()
		synctest.Wait()
		stop()
		if !returned.Load() {
			t.Fatal("Run returned before the run in progress did")
		}
		if got := runRowOf(t, pool, "f"); got != succeeded {
			t.Fatalf("task_runs after the cancelled run = %+v, want %+v", got, succeeded)
		}
		if issues = runIssues(t, store, "f"); len(issues) != 0 {
			t.Fatalf("run issues after the cancelled run = %+v, want none", issues)
		}
		want := []time.Duration{0, time.Hour, 3 * time.Hour, 3*time.Hour + 30*time.Minute}
		mu.Lock()
		defer mu.Unlock()
		if !slices.Equal(starts, want) {
			t.Fatalf("runs started at %v, want %v", starts, want)
		}
	})
}

type queryStart func(context.Context)

func (f queryStart) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	f(ctx)
	return ctx
}

func (queryStart) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestListKeepsStatusCoherentWhileJobsChange(t *testing.T) {
	pool := newPool(t)
	type readKey struct{}
	paused, resume := make(chan struct{}), make(chan struct{})
	var pauseOnce sync.Once
	config := pool.Config()
	config.ConnConfig.Tracer = queryStart(func(ctx context.Context) {
		if ctx.Value(readKey{}) == nil {
			return
		}
		pauseOnce.Do(func() {
			close(paused)
			select {
			case <-resume:
			case <-ctx.Done():
			}
		})
	})
	traced, err := pgxpool.NewWithConfig(t.Context(), config)
	ok(t, err)
	defer traced.Close()

	startedA, finishA, startedB := make(chan struct{}), make(chan struct{}), make(chan struct{})
	first := true
	mgr := tasks.NewManager(tasks.NewStore(traced))
	handleA := mgr.Register(tasks.Job{Name: "a", Schedule: "0 0 * * *", Run: func(ctx context.Context, _ *tasks.Report) error {
		if !first {
			return &tasks.Failure{Subject: "a", Reason: "r1", Params: map[string]string{"error": "second run failed"}, Message: "second run failed"}
		}
		first = false
		close(startedA)
		select {
		case <-finishA:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}})
	handleB := mgr.Register(tasks.Job{Name: "b", Schedule: "0 0 * * *", Run: func(ctx context.Context, _ *tasks.Report) error {
		close(startedB)
		<-ctx.Done()
		return ctx.Err()
	}})
	defer start(t, mgr)()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	wait := func(ch <-chan struct{}, what string) {
		t.Helper()
		select {
		case <-ch:
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s", what)
		}
	}
	wait(startedA, "a to start")
	handleA.Request()
	type result struct {
		statuses []tasks.Status
		err      error
	}
	read := make(chan result, 1)
	go func() {
		statuses, err := mgr.List(context.WithValue(ctx, readKey{}, true))
		read <- result{statuses, err}
	}()
	wait(paused, "the database read to pause")
	close(finishA)
	wait(startedB, "a's runs to finish and b to start")
	requested := make(chan struct{})
	go func() { handleB.Request(); close(requested) }()
	wait(requested, "Request to return while the read is paused")
	close(resume)

	select {
	case got := <-read:
		ok(t, got.err)
		if len(got.statuses) != 2 || got.statuses[0].Name != "a" || got.statuses[1].Name != "b" {
			t.Fatalf("List = %+v, want a then b", got.statuses)
		}
		statusA, statusB := got.statuses[0], got.statuses[1]
		before := statusA.State == tasks.Running && statusA.Queued && statusB.State == tasks.Pending && !statusB.Queued
		after := statusA.State == tasks.Idle && !statusA.Queued && statusB.State == tasks.Running
		if !before && !after {
			t.Errorf("schedule = %+v, want one snapshot before or after the jobs traded places", got.statuses)
		}
		last := runRowOf(t, pool, "a")
		if statusA.Failure != nil {
			if statusA.Failures != 1 || statusA.Failure.Params["error"] != "second run failed" ||
				!statusA.StartedAt.Equal(last.started) || !statusA.FinishedAt.Equal(last.finished) {
				t.Errorf("a = %+v, want its recorded failure and matching run metadata", statusA)
			}
		} else if statusA.Failures != 0 {
			t.Errorf("a = %+v, want no failures without a run issue", statusA)
		}
	case <-ctx.Done():
		t.Fatal("List did not return after resuming the database read")
	}
}

func TestFailedRecordingKeepsTheLastStoredOutcomeAndUpdatesTheSchedule(t *testing.T) {
	pool := newPool(t)
	_, err := pool.Exec(t.Context(), `
		CREATE FUNCTION reject_run_deletion() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN RAISE EXCEPTION 'cannot delete run issue'; END $$;
		CREATE TRIGGER reject_run_deletion BEFORE DELETE ON issues FOR EACH ROW
		WHEN (OLD.scope = 'run') EXECUTE FUNCTION reject_run_deletion()`)
	ok(t, err)
	synctest.Test(t, func(t *testing.T) {
		begin := time.Now()
		store := tasks.NewStore(pool)
		mgr := tasks.NewManager(store)
		var calls atomic.Int32
		handle := mgr.Register(tasks.Job{
			Name: "f", Schedule: "0 0 * * *", Backoff: func(int) time.Duration { return time.Hour },
			Run: func(context.Context, *tasks.Report) error {
				if calls.Add(1) == 2 {
					return nil
				}
				return &tasks.Failure{Subject: "f", Reason: "r1", Message: "failed"}
			},
		})
		defer start(t, mgr)()
		synctest.Wait()
		previous := runRowOf(t, pool, "f")
		previousIssues := runIssues(t, store, "f")
		if len(previousIssues) != 1 {
			t.Fatalf("run issues after the first failure = %+v, want one", previousIssues)
		}

		time.Sleep(15 * time.Minute)
		handle.Request() // success, but deleting the previous failure rolls back the recording
		synctest.Wait()
		if got := runRowOf(t, pool, "f"); got != previous {
			t.Fatalf("record after rollback = %+v, want %+v", got, previous)
		}
		if got := runIssues(t, store, "f"); !reflect.DeepEqual(got, previousIssues) {
			t.Fatalf("run issues after rollback = %+v, want %+v", got, previousIssues)
		}
		status, err := handle.Status(t.Context())
		ok(t, err)
		if !status.StartedAt.Equal(previous.started) || !status.FinishedAt.Equal(previous.finished) || status.Failures != 1 ||
			status.Failure == nil || !reflect.DeepEqual(*status.Failure, previousIssues[0]) {
			t.Errorf("status after rollback = %+v, want the previous durable failure", status)
		}
		if next := begin.Add(24 * time.Hour); status.State != tasks.Idle || !status.NextAt.Equal(next) {
			t.Fatalf("schedule after rollback = %+v, want idle until %v based on the in-memory success", status, next)
		}

		time.Sleep(24*time.Hour - 16*time.Minute)
		synctest.Wait()
		if got := calls.Load(); got != 2 {
			t.Fatalf("callback ran %d times before its next due time, want 2", got)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if row := runRowOf(t, pool, "f"); !row.finished.Equal(status.NextAt) || row.failures != 1 {
			t.Fatalf("run after the in-memory success = %+v, want its first consecutive failure at %v", row, status.NextAt)
		}
	})
}

func TestShutdownRecordsAnAlreadyFinishedRun(t *testing.T) {
	pool := newPool(t)
	lock, err := pool.Begin(t.Context())
	ok(t, err)
	defer func() { _ = lock.Rollback(t.Context()) }()
	_, err = lock.Exec(t.Context(), "LOCK TABLE task_runs IN SHARE MODE")
	ok(t, err)

	mgr := tasks.NewManager(tasks.NewStore(pool))
	mgr.Register(tasks.Job{Name: "a", Schedule: "0 0 * * *", Run: func(context.Context, *tasks.Report) error { return nil }})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- mgr.Run(ctx) }()
	// The startup read can pass the lock; only recording the finished callback will wait.
	waitUntil(t, func() bool { return blockedBy(t, pool, lock.Conn().PgConn().PID()) })
	cancel()
	select {
	case err := <-done:
		t.Fatalf("Run returned before recording could finish: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	ok(t, lock.Rollback(t.Context()))
	select {
	case err := <-done:
		ok(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not finish after the lock was released")
	}
	if row := runRowOf(t, pool, "a"); row.failures != 0 || row.finished.IsZero() {
		t.Fatalf("recorded run = %+v, want a finished success", row)
	}
}

func TestTypedNilFailureIsReportedAsUnexpected(t *testing.T) {
	pool := newPool(t)
	synctest.Test(t, func(t *testing.T) {
		mgr := tasks.NewManager(tasks.NewStore(pool))
		handle := mgr.Register(tasks.Job{Name: "f", Schedule: "0 0 * * *", Run: func(context.Context, *tasks.Report) error {
			var failure *tasks.Failure
			return failure
		}})
		defer start(t, mgr)()
		synctest.Wait()

		status, err := handle.Status(t.Context())
		ok(t, err)
		if status.Failures != 1 || status.Failure == nil || status.Failure.Reason != tasks.ReasonUnexpectedError ||
			status.Failure.Subject != "f" || status.Failure.Params["error"] == "" {
			t.Fatalf("status = %+v, want one unexpected run failure for f", status)
		}
	})
}

func TestRunScopeIsWrittenByTheManagerOnly(t *testing.T) {
	pool := newPool(t)
	synctest.Test(t, func(t *testing.T) {
		store := tasks.NewStore(pool)
		var report *tasks.Report
		var rejected, queryErr error
		var written int
		mgr := tasks.NewManager(store)
		handle := mgr.Register(tasks.Job{Name: "k", Schedule: "0 0 * * *", Run: func(ctx context.Context, r *tasks.Report) error {
			report = r
			rejected = r.Reconcile(ctx, "run", []tasks.Issue{{Subject: "x", Reason: "r1"}})
			// The manager has not recorded the run yet, so any row in scope run is the job's.
			queryErr = pool.QueryRow(ctx, "SELECT count(*) FROM issues WHERE scope = 'run'").Scan(&written)
			if queryErr != nil {
				return queryErr
			}
			return &tasks.Failure{Reason: "r1", Subject: "s1", Message: "m1"}
		}})
		stop := start(t, mgr)
		synctest.Wait()
		stop()

		ok(t, queryErr)
		if rejected == nil || written != 0 {
			t.Fatalf("Report.Reconcile of run = %v with %d rows written, want an error and none", rejected, written)
		}
		if err := handle.Clear(t.Context(), "run"); err == nil {
			t.Fatal("Handle.Clear of run succeeded")
		}
		if issues := runIssues(t, store, "k"); len(issues) != 1 || issues[0].Subject != "s1" {
			t.Fatalf("run issues = %+v, want only the failure s1", issues)
		}
		if err := report.Reconcile(t.Context(), "a", []tasks.Issue{{Subject: "x", Reason: "r1"}}); err == nil {
			t.Fatal("Report.Reconcile after its run succeeded")
		}
		if got := list(t, store, true); len(got) != 1 {
			t.Fatalf("issues = %+v, want only the failure", got)
		}
	})
}

func TestRunReconcilesItsScopesAndLeavesOthersAlone(t *testing.T) {
	pool := newPool(t)
	synctest.Test(t, func(t *testing.T) {
		begin := time.Now()
		store := tasks.NewStore(pool)
		seed := store.Reporter("j")
		issue := func(subject string, reason tasks.IssueReason, detail string) tasks.Issue {
			return tasks.Issue{Subject: subject, Reason: reason, Params: map[string]string{"detail": detail}}
		}
		ok(t, seed.Reconcile(t.Context(), "a", []tasks.Issue{issue("A", "r1", "m"), issue("B", "r1", "m"), issue("C", "r1", "m")}))
		ok(t, seed.Reconcile(t.Context(), "b", []tasks.Issue{issue("X", "r1", "m")}))
		stored := bySubject(list(t, store, true), "a")
		ok(t, store.DismissIssue(t.Context(), stored["A"].ID))
		ok(t, store.MarkNotified(t.Context(), stored["A"].ID, stored["A"].FirstSeenAt))
		ok(t, store.DismissIssue(t.Context(), stored["B"].ID))
		ok(t, store.MarkNotified(t.Context(), stored["B"].ID, stored["B"].FirstSeenAt))
		before := bySubject(list(t, store, true), "a")
		time.Sleep(time.Hour)

		versions := func(ctx context.Context) (map[string]string, error) {
			rows, err := pool.Query(ctx, "SELECT subject, xmin::text FROM issues")
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			out := map[string]string{}
			for rows.Next() {
				var subject, xmin string
				if err := rows.Scan(&subject, &xmin); err != nil {
					return nil, err
				}
				out[subject] = xmin
			}
			return out, rows.Err()
		}
		set := []tasks.Issue{issue("A", "r1", "new detail"), issue("B", "r2", "m"), issue("D", "r1", "m")}
		var reconcileErrs [3]error
		var queryErr error
		var rowVersions [3]map[string]string
		var lastIssueID [3]int64
		mgr := tasks.NewManager(store)
		handle := mgr.Register(tasks.Job{Name: "j", Schedule: "0 0 * * *", Run: func(ctx context.Context, r *tasks.Report) error {
			for i, issues := range [][]tasks.Issue{set, set, {issue("D", "r1", "m"), issue("D", "r2", "m")}} {
				reconcileErrs[i] = r.Reconcile(ctx, "a", issues)
				if rowVersions[i], queryErr = versions(ctx); queryErr != nil {
					return queryErr
				}
				if queryErr = pool.QueryRow(ctx, "SELECT last_value FROM issues_id_seq").Scan(&lastIssueID[i]); queryErr != nil {
					return queryErr
				}
			}
			return nil
		}})
		stop := start(t, mgr)
		synctest.Wait()
		stop()

		ok(t, queryErr)
		if reconcileErrs[0] != nil || reconcileErrs[1] != nil || reconcileErrs[2] == nil {
			t.Fatalf("reconciles = %v; want success, success and an error for the duplicate subject", reconcileErrs)
		}
		if !maps.Equal(rowVersions[0], rowVersions[1]) || !maps.Equal(rowVersions[1], rowVersions[2]) {
			t.Fatalf("a repeated or rejected reconcile wrote rows: %v", rowVersions)
		}
		if lastIssueID[0] != lastIssueID[1] || lastIssueID[1] != lastIssueID[2] {
			t.Fatalf("a repeated or rejected reconcile allocated issue IDs: %v", lastIssueID)
		}
		all := list(t, store, true)
		after := bySubject(all, "a")
		aIssue, bIssue, dIssue := after["A"], after["B"], after["D"]
		if aIssue.Params["detail"] != "new detail" || !aIssue.FirstSeenAt.Equal(before["A"].FirstSeenAt) ||
			aIssue.DismissedAt == nil || !aIssue.DismissedAt.Equal(*before["A"].DismissedAt) ||
			aIssue.NotifiedAt == nil || !aIssue.NotifiedAt.Equal(*before["A"].NotifiedAt) {
			t.Errorf("A = %+v, want the new detail with its first seen, dismissal and notification kept (%+v)", aIssue, before["A"])
		}
		if bIssue.Reason != "r2" || !bIssue.FirstSeenAt.Equal(begin.Add(time.Hour)) || bIssue.DismissedAt != nil || bIssue.NotifiedAt != nil {
			t.Errorf("B = %+v, want r2 first seen at 1 h, neither dismissed nor notified", bIssue)
		}
		if dIssue.Reason != "r1" || !dIssue.FirstSeenAt.Equal(begin.Add(time.Hour)) {
			t.Errorf("D = %+v, want r1 first seen at 1 h", dIssue)
		}
		if _, ok := after["C"]; ok || len(after) != 3 {
			t.Errorf("scope a = %v, want A, B and D", subjects(bySubjectList(all, "a")))
		}
		if got := subjects(bySubjectList(all, "b")); !slices.Equal(got, []string{"X"}) {
			t.Errorf("scope b = %v, want X untouched", got)
		}

		ok(t, handle.Clear(t.Context(), "b"))
		if got := bySubject(list(t, store, true), "b"); len(got) != 0 {
			t.Errorf("scope b after Clear = %v, want none", got)
		}
	})
}

func TestRequestBeforeRunIsKept(t *testing.T) {
	pool := newPool(t)
	synctest.Test(t, func(t *testing.T) {
		begin := time.Now()
		for _, name := range []tasks.TaskName{"a", "b", "c"} {
			seedRun(t, pool, name, begin.Add(-time.Hour))
		}
		log := &eventLog{begin: begin}
		mgr := tasks.NewManager(tasks.NewStore(pool))
		mgr.Register(log.job("a", "0 12 * * *"))
		b := mgr.Register(log.job("b", "0 12 * * *"))
		mgr.Register(log.job("c", "0 12 * * *"))
		if !mgr.Request("a") || mgr.Request("missing") {
			t.Fatal("Request must report whether a job of that name is registered")
		}
		b.Request()

		stop := start(t, mgr)
		time.Sleep(2*time.Hour + 30*time.Minute)
		synctest.Wait()
		stop()
		var started []string
		for _, e := range log.all() {
			if e.start {
				started = append(started, string(e.name))
			}
		}
		slices.Sort(started)
		if !slices.Equal(started, []string{"a", "b"}) {
			t.Fatalf("jobs run = %v, want only the requested a and b", started)
		}
	})
}

func TestRegisterRejectsInvalidJobs(t *testing.T) {
	pool := newPool(t)
	noop := func(context.Context, *tasks.Report) error { return nil }
	panics := func(f func()) (panicked bool) {
		defer func() { panicked = recover() != nil }()
		f()
		return false
	}
	newManager := func() *tasks.Manager { return tasks.NewManager(tasks.NewStore(pool)) }

	mgr := newManager()
	mgr.Register(tasks.Job{Name: "a", Schedule: "0 0 * * *", Run: noop})
	for name, register := range map[string]func(){
		"a name registered twice": func() { mgr.Register(tasks.Job{Name: "a", Schedule: "0 0 * * *", Run: noop}) },
		"an empty Schedule":       func() { newManager().Register(tasks.Job{Name: "b", Run: noop}) },
		"a day-of-week field":     func() { newManager().Register(tasks.Job{Name: "b", Schedule: "0 3 * * 1", Run: noop}) },
		"a minute out of range":   func() { newManager().Register(tasks.Job{Name: "b", Schedule: "60 3 * * *", Run: noop}) },
		"an hour out of range":    func() { newManager().Register(tasks.Job{Name: "b", Schedule: "0 24 * * *", Run: noop}) },
		"a zero step":             func() { newManager().Register(tasks.Job{Name: "b", Schedule: "*/0 * * * *", Run: noop}) },
	} {
		if !panics(register) {
			t.Errorf("Register accepted %s", name)
		}
	}

	synctest.Test(t, func(t *testing.T) {
		running := newManager()
		stop := start(t, running)
		synctest.Wait()
		if !panics(func() { running.Register(tasks.Job{Name: "b", Schedule: "0 0 * * *", Run: noop}) }) {
			t.Error("Register accepted a job after Run")
		}
		stop()
		if !panics(func() { _ = running.Run(t.Context()) }) {
			t.Error("Run did not panic on its second call")
		}
	})
}

func TestRunPanicsOnNonPositiveBackoff(t *testing.T) {
	pool := newPool(t)
	synctest.Test(t, func(t *testing.T) {
		mgr := tasks.NewManager(tasks.NewStore(pool))
		mgr.Register(tasks.Job{
			Name: "f", Schedule: "0 0 * * *", Backoff: func(int) time.Duration { return 0 },
			Run: func(context.Context, *tasks.Report) error { return errors.New("boom") },
		})
		ctx, cancel := context.WithCancel(t.Context())
		recovered := make(chan any, 1)
		go func() {
			defer func() { recovered <- recover() }()
			_ = mgr.Run(ctx)
		}()
		synctest.Wait()
		cancel()
		if <-recovered == nil {
			t.Fatal("Run kept scheduling a job whose backoff is not positive")
		}
	})
}

func TestRunFailsWhenTaskRunsCannotBeRead(t *testing.T) {
	pool := newPool(t)
	var ran atomic.Bool
	mgr := tasks.NewManager(tasks.NewStore(pool))
	mgr.Register(tasks.Job{Name: "a", Schedule: "0 0 * * *", Run: func(context.Context, *tasks.Report) error {
		ran.Store(true)
		return nil
	}})
	pool.Close()

	if err := mgr.Run(t.Context()); err == nil || ran.Load() {
		t.Fatalf("Run = %v, job ran = %t; want an error before any run", err, ran.Load())
	}
}
