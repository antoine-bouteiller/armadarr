package tasks

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks/internal/sqlc"
)

// ClearIn resets the entire source, including any run failure, with its configuration.
func (r *Reporter) ClearIn(ctx context.Context, tx pgx.Tx) error {
	return r.store.queries.WithTx(tx).DeleteSourceIssues(ctx, sqlc.IssueSource(r.source))
}

// ReconcileIn updates one scope atomically with the state it describes.
func (r *Reporter) ReconcileIn(ctx context.Context, tx pgx.Tx, scope string, issues []Issue) error {
	if scope == runScope {
		return errReservedScope
	}
	return reconcileIn(ctx, r.store.queries.WithTx(tx), r.source, scope, issues)
}
