package tasks

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks/internal/sqlc"
)

// lastRuns returns the stored last run of every job that has one.
func (s *Store) lastRuns(ctx context.Context) (map[TaskName]sqlc.TaskRun, error) {
	rows, err := s.queries.ListTaskRuns(ctx)
	if err != nil {
		return nil, fmt.Errorf("list task runs: %w", err)
	}
	runs := make(map[TaskName]sqlc.TaskRun, len(rows))
	for _, row := range rows {
		runs[TaskName(row.Name)] = row
	}
	return runs, nil
}

// loadRunOutcomes adds the last recorded run and its issue from one database snapshot.
func (s *Store) loadRunOutcomes(ctx context.Context, statuses []Status) error {
	if len(statuses) == 0 {
		return nil
	}
	names := make([]string, len(statuses))
	positions := make(map[string]int, len(statuses))
	for i, status := range statuses {
		names[i] = string(status.Name)
		positions[names[i]] = i
	}
	rows, err := s.queries.ListRunOutcomes(ctx, names)
	if err != nil {
		return fmt.Errorf("list run outcomes: %w", err)
	}
	for _, row := range rows {
		run := row.TaskRun
		status := &statuses[positions[string(run.Name)]]
		status.StartedAt, status.FinishedAt, status.Failures = run.StartedAt, run.FinishedAt, int(run.Failures)
		if row.ID.Valid {
			status.Failure = &StoredIssue{
				ID: row.ID.Bytes, Source: IssueSource(run.Name), Scope: runScope,
				Issue:       Issue{Subject: row.Subject.String, Reason: IssueReason(row.Reason.IssueReason), Message: row.Message.String},
				FirstSeenAt: *row.FirstSeenAt, DismissedAt: row.DismissedAt, NotifiedAt: row.NotifiedAt,
			}
		}
	}
	return nil
}

// recordRun writes the job's last run and reconciles its scope run in one transaction: empty
// without a failure, the failure alone otherwise.
func (s *Store) recordRun(ctx context.Context, name TaskName, startedAt, finishedAt time.Time, failures int, failure *Failure) error {
	var issues []Issue
	if failure != nil {
		issues = []Issue{{Subject: failure.Subject, Reason: failure.Reason, Message: failure.Message}}
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		if err := queries.UpsertTaskRun(ctx, sqlc.UpsertTaskRunParams{
			Name: sqlc.TaskName(name), StartedAt: startedAt, FinishedAt: finishedAt, Failures: int32(failures), //nolint:gosec // a count of consecutive runs
		}); err != nil {
			return fmt.Errorf("record run of %s: %w", name, err)
		}
		return reconcileIn(ctx, queries, IssueSource(name), runScope, issues)
	})
}
