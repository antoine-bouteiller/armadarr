package tasks_test

import (
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func TestSourceResetAndReconciliationShareCallerTransaction(t *testing.T) {
	ctx := t.Context()
	pool := newPool(t)
	store := tasks.NewStore(pool)
	reporter := store.Reporter("p")
	issues := []tasks.Issue{{Subject: "old", Reason: "r1"}}
	ok(t, reporter.Reconcile(ctx, "one", issues))
	ok(t, store.Reporter("j").Reconcile(ctx, "one", issues))
	transaction, err := pool.Begin(ctx)
	ok(t, err)
	defer func() { _ = transaction.Rollback(ctx) }()
	ok(t, reporter.ClearIn(ctx, transaction))
	ok(t, reporter.ReconcileIn(ctx, transaction, "two", []tasks.Issue{{Subject: "new", Reason: "r2"}}))
	if err := reporter.ReconcileIn(ctx, transaction, "run", nil); err == nil {
		t.Fatal("reconciled manager-owned scope")
	}
	if got := keys(list(t, store, true)); len(got) != 2 || got[1] != "p/one/old" {
		t.Fatal(got)
	}
	ok(t, transaction.Commit(ctx))
	if got := keys(list(t, store, true)); len(got) != 2 || got[0] != "j/one/old" || got[1] != "p/two/new" {
		t.Fatal(got)
	}
}
