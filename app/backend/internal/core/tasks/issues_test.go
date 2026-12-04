package tasks_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func TestPendingIssuesGoToTheNotifierOnceUntilTheirReasonChanges(t *testing.T) {
	pool := newPool(t)
	synctest.Test(t, func(t *testing.T) {
		store := tasks.NewStore(pool)
		reporter := store.Reporter("j")
		set := func(reasonOfP tasks.IssueReason) []tasks.Issue {
			return []tasks.Issue{{Subject: "P", Reason: reasonOfP, Message: "m"}, {Subject: "Q", Reason: "r1", Message: "m"}, {Subject: "R", Reason: "r1", Message: "m"}}
		}
		ok(t, reporter.Reconcile(t.Context(), "s", set("r1")))
		stored := bySubject(list(t, store, true), "s")
		ok(t, store.DismissIssue(t.Context(), stored["Q"].ID))
		ok(t, store.MarkNotified(t.Context(), stored["R"].ID, stored["R"].FirstSeenAt))

		pending, err := store.PendingIssues(t.Context())
		ok(t, err)
		if !slices.Equal(subjects(pending), []string{"P"}) {
			t.Fatalf("pending = %v, want only P", subjects(pending))
		}

		pIssue := stored["P"]
		ok(t, store.MarkNotified(t.Context(), pIssue.ID, pIssue.FirstSeenAt))
		if pending, err = store.PendingIssues(t.Context()); err != nil || len(pending) != 0 {
			t.Fatalf("pending after MarkNotified = %v, %v; want none", pending, err)
		}

		time.Sleep(time.Hour)
		ok(t, reporter.Reconcile(t.Context(), "s", set("r2")))
		ok(t, store.MarkNotified(t.Context(), pIssue.ID, pIssue.FirstSeenAt)) // the notifier read P before it changed
		if pending, err = store.PendingIssues(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(subjects(pending), []string{"P"}) || !pending[0].FirstSeenAt.Equal(pIssue.FirstSeenAt.Add(time.Hour)) {
			t.Fatalf("pending after the reason change = %+v, want P first seen 1 h later", pending)
		}

		// The clock has not advanced since r2 was stored, but its acknowledgement must go stale.
		pIssue = pending[0]
		ok(t, reporter.Reconcile(t.Context(), "s", set("r1")))
		ok(t, store.MarkNotified(t.Context(), pIssue.ID, pIssue.FirstSeenAt))
		pending, err = store.PendingIssues(t.Context())
		ok(t, err)
		if !slices.Equal(subjects(pending), []string{"P"}) || pending[0].Reason != "r1" ||
			pending[0].FirstSeenAt.Sub(pIssue.FirstSeenAt) < time.Microsecond {
			t.Fatalf("pending after another reason change at the same time = %+v, want P with a new timestamp", pending)
		}
	})
}

func TestIssuesListNewestFirstAndDismissedOnlyWhenAsked(t *testing.T) {
	pool := newPool(t)
	synctest.Test(t, func(t *testing.T) {
		store := tasks.NewStore(pool)
		reporter := store.Reporter("j")
		seen := []tasks.Issue{}
		for _, subject := range []string{"old", "mid", "new"} {
			seen = append(seen, tasks.Issue{Subject: subject, Reason: "r1", Message: "m"})
			ok(t, reporter.Reconcile(t.Context(), "s", seen))
			time.Sleep(time.Hour)
		}
		mid := idOf(t, store, "mid")

		ok(t, store.DismissIssue(t.Context(), mid))
		if got := subjects(list(t, store, false)); !slices.Equal(got, []string{"new", "old"}) {
			t.Fatalf("list = %v, want [new old]", got)
		}
		all := list(t, store, true)
		if got := subjects(all); !slices.Equal(got, []string{"new", "mid", "old"}) || all[1].DismissedAt == nil {
			t.Fatalf("list with dismissed = %+v, want new, mid (dismissed), old", all)
		}
		pending, err := store.PendingIssues(t.Context())
		ok(t, err)
		if got := subjects(pending); !slices.Equal(got, []string{"old", "new"}) {
			t.Fatalf("pending = %v, want oldest first without the dismissed issue", got)
		}

		ok(t, store.RestoreIssue(t.Context(), mid))
		if got := subjects(list(t, store, false)); !slices.Equal(got, []string{"new", "mid", "old"}) {
			t.Fatalf("list after restore = %v, want [new mid old]", got)
		}

		ok(t, reporter.Reconcile(t.Context(), "s", nil)) // mid is resolved
		for name, call := range map[string]func() error{
			"dismiss": func() error { return store.DismissIssue(t.Context(), mid) },
			"restore": func() error { return store.RestoreIssue(t.Context(), mid) },
			"unknown": func() error { return store.DismissIssue(t.Context(), uuid.New()) },
		} {
			if err := call(); !errors.Is(err, tasks.ErrIssueNotFound) {
				t.Errorf("%s of a missing issue = %v, want ErrIssueNotFound", name, err)
			}
		}
	})
}

func TestFailedReconcileLeavesScopeUnchanged(t *testing.T) {
	pool := newPool(t)
	store := tasks.NewStore(pool)
	reporter := store.Reporter("j")
	ok(t, reporter.Reconcile(t.Context(), "s", []tasks.Issue{
		{Subject: "x", Reason: "r1", Message: "old"}, {Subject: "y", Reason: "r1", Message: "m"},
	}))

	// y would be deleted and x updated before z, whose reason is no issue_reason, fails.
	err := reporter.Reconcile(t.Context(), "s", []tasks.Issue{
		{Subject: "x", Reason: "r1", Message: "new"}, {Subject: "z", Reason: "unknown", Message: "m"},
	})
	if err == nil {
		t.Fatal("reconcile with a reason outside issue_reason succeeded")
	}
	stored := bySubject(list(t, store, true), "s")
	if len(stored) != 2 || stored["x"].Message != "old" || stored["y"].Subject != "y" {
		t.Fatalf("scope after the failed reconcile = %+v, want x (old) and y", stored)
	}
}

func TestReporterNeedsNoJob(t *testing.T) {
	pool := newPool(t)
	jobSource, poller := tasks.NewStore(pool).Reporter("j"), tasks.NewStore(pool).Reporter("p")
	ok(t, jobSource.Reconcile(t.Context(), "a", []tasks.Issue{{Subject: "S1", Reason: "r1", Message: "m"}}))
	ok(t, poller.Reconcile(t.Context(), "a", []tasks.Issue{{Subject: "S2", Reason: "r1", Message: "m"}}))

	fresh := tasks.NewStore(pool)
	if got := keys(list(t, fresh, true)); !slices.Equal(got, []string{"j/a/S1", "p/a/S2"}) {
		t.Fatalf("issues = %v, want one of each source", got)
	}
	var runs int
	ok(t, pool.QueryRow(t.Context(), "SELECT count(*) FROM task_runs").Scan(&runs))
	if runs != 0 {
		t.Fatalf("task_runs rows = %d, want none", runs)
	}

	if err := poller.Reconcile(t.Context(), "run", []tasks.Issue{{Subject: "S3", Reason: "r1", Message: "m"}}); err == nil {
		t.Fatal("reporter reconciled the scope run")
	}
	ok(t, poller.Reconcile(t.Context(), "a", nil))
	if got := keys(list(t, fresh, true)); !slices.Equal(got, []string{"j/a/S1"}) {
		t.Fatalf("issues = %v, want only the job's", got)
	}
}

const holdKey = 7342

func TestConcurrentReconcilesOfOneScopeReplaceItInTurn(t *testing.T) {
	pool := newPool(t)
	store := tasks.NewStore(pool)
	reporter := store.Reporter("j")
	// An insert of subject a waits for holdKey, which holds the first reconcile halfway through.
	_, err := pool.Exec(t.Context(), fmt.Sprintf(`
		CREATE FUNCTION hold() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN PERFORM pg_advisory_xact_lock(%d); RETURN NEW; END $$;
		CREATE TRIGGER hold BEFORE INSERT ON issues FOR EACH ROW WHEN (NEW.subject = 'a') EXECUTE FUNCTION hold()`, holdKey))
	ok(t, err)
	holder, err := pool.Begin(t.Context())
	ok(t, err)
	defer func() { _ = holder.Rollback(t.Context()) }()
	_, err = holder.Exec(t.Context(), "SELECT pg_advisory_xact_lock($1)", holdKey)
	ok(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	reconcile := func(scope, subject string) <-chan error {
		done := make(chan error, 1)
		go func() {
			done <- reporter.Reconcile(ctx, scope, []tasks.Issue{{Subject: subject, Reason: "r1", Message: "m"}})
		}()
		return done
	}
	finish := func(done <-chan error, timeout time.Duration, which string) {
		t.Helper()
		select {
		case err := <-done:
			ok(t, err)
		case <-time.After(timeout):
			t.Fatalf("%s reconcile did not finish", which)
		}
	}
	first := reconcile("s", "a")
	waitUntil(t, func() bool { return blockedBy(t, pool, holder.Conn().PgConn().PID()) })

	// Another scope of the same source does not wait for the first.
	finish(reconcile("other", "o"), 2*time.Second, "other-scope")

	second := reconcile("s", "b")
	select {
	case err := <-second:
		t.Fatalf("same-scope reconcile finished while the first was still held: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	ok(t, holder.Rollback(t.Context()))
	finish(first, 2*time.Second, "first")
	finish(second, 2*time.Second, "second")

	if got := subjects(bySubjectList(list(t, store, true), "s")); !slices.Equal(got, []string{"b"}) {
		t.Fatalf("scope after two concurrent reconciles = %v, want the later set alone", got)
	}
}

func waitUntil(t *testing.T, condition func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if condition() {
			return
		}
	}
	t.Fatal("condition not reached")
}
