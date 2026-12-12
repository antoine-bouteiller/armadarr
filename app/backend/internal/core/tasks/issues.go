package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks/internal/sqlc"
)

// Issue is one problem a source found: what is wrong (Subject) and why.
type Issue struct {
	Subject string
	Reason  IssueReason
	Params  map[string]string
}

// StoredIssue is an Issue as stored for a source and scope.
type StoredIssue struct {
	ID     int32
	Source IssueSource
	Scope  string
	Issue
	FirstSeenAt time.Time
	DismissedAt *time.Time
	NotifiedAt  *time.Time
}

// ErrIssueNotFound reports an issue id that is no longer stored.
var ErrIssueNotFound = errors.New("issue not found")

var errReservedScope = errors.New("the scope " + runScope + " is written by the task manager only")

// Store persists issues and task runs in PostgreSQL.
type Store struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

// NewStore returns a store over pool.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool, queries: sqlc.New(pool)} }

// Reporter reconciles the issues of one source for a component that is not a scheduled job.
type Reporter struct {
	store  *Store
	source IssueSource
}

// Reporter returns a Reporter bound to source.
func (s *Store) Reporter(source IssueSource) *Reporter { return &Reporter{store: s, source: source} }

// Reconcile makes issues the current set of scope: it inserts new issues, updates the params
// of those that remain, restarts those whose reason changed and deletes the others, in one
// transaction. It rejects the scope run and a set naming one subject twice.
func (r *Reporter) Reconcile(ctx context.Context, scope string, issues []Issue) error {
	return r.store.reconcileScope(ctx, r.source, scope, issues)
}

func (s *Store) reconcileScope(ctx context.Context, source IssueSource, scope string, issues []Issue) error {
	if scope == runScope {
		return errReservedScope
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return reconcileIn(ctx, s.queries.WithTx(tx), source, scope, issues)
	})
}

func reconcileIn(ctx context.Context, queries *sqlc.Queries, source IssueSource, scope string, issues []Issue) error {
	// Slices are never nil: a nil array reaches SQL as NULL, which matches no row.
	count := len(issues)
	subjects := make([]string, 0, count)
	reasons := make([]string, 0, count)
	params := make([][]byte, 0, count)
	seen := make(map[string]bool, count)
	for _, issue := range issues {
		if seen[issue.Subject] {
			return fmt.Errorf("reconcile %s %q: subject %q is named twice", source, scope, issue.Subject)
		}
		seen[issue.Subject] = true
		subjects = append(subjects, issue.Subject)
		reasons = append(reasons, string(issue.Reason))
		raw := []byte("{}")
		if len(issue.Params) > 0 {
			var err error
			raw, err = json.Marshal(issue.Params)
			if err != nil {
				return fmt.Errorf("encode params for %s %q: %w", source, issue.Subject, err)
			}
		}
		params = append(params, raw)
	}
	if err := queries.LockScope(ctx, sqlc.LockScopeParams{Source: string(source), Scope: scope}); err != nil {
		return fmt.Errorf("reconcile %s %q: %w", source, scope, err)
	}
	if err := queries.DeleteIssuesOutside(ctx, sqlc.DeleteIssuesOutsideParams{
		Source: sqlc.IssueSource(source), Scope: scope, Subjects: subjects,
	}); err != nil {
		return fmt.Errorf("reconcile %s %q: %w", source, scope, err)
	}
	if count == 0 {
		return nil
	}
	if err := queries.UpsertIssues(ctx, sqlc.UpsertIssuesParams{
		Source: sqlc.IssueSource(source), Scope: scope, Subjects: subjects,
		Reasons: reasons, Params: params, SeenAt: time.Now(),
	}); err != nil {
		return fmt.Errorf("reconcile %s %q: %w", source, scope, err)
	}
	return nil
}

// ListIssues returns issues by FirstSeenAt, newest first, dismissed ones only when asked.
func (s *Store) ListIssues(ctx context.Context, includeDismissed bool) ([]StoredIssue, error) {
	rows, err := s.queries.ListIssues(ctx, includeDismissed)
	if err != nil {
		return nil, fmt.Errorf("list issues: %w", err)
	}
	return issuesFromRows(rows), nil
}

// DismissIssue hides an issue from the default list and from notification while it lasts.
func (s *Store) DismissIssue(ctx context.Context, id int32) error {
	count, err := s.queries.DismissIssue(ctx, sqlc.DismissIssueParams{ID: id, DismissedAt: ptr(time.Now())})
	if err != nil {
		return fmt.Errorf("dismiss issue: %w", err)
	}
	if count == 0 {
		return ErrIssueNotFound
	}
	return nil
}

// RestoreIssue undoes DismissIssue.
func (s *Store) RestoreIssue(ctx context.Context, id int32) error {
	count, err := s.queries.RestoreIssue(ctx, id)
	if err != nil {
		return fmt.Errorf("restore issue: %w", err)
	}
	if count == 0 {
		return ErrIssueNotFound
	}
	return nil
}

// PendingIssues returns issues neither dismissed nor notified, by FirstSeenAt, oldest first.
func (s *Store) PendingIssues(ctx context.Context) ([]StoredIssue, error) {
	rows, err := s.queries.ListPendingIssues(ctx)
	if err != nil {
		return nil, fmt.Errorf("list pending issues: %w", err)
	}
	return issuesFromRows(rows), nil
}

// MarkNotified sets NotifiedAt of an issue still first seen at firstSeenAt. It changes nothing,
// without error, for an issue gone or changed since.
func (s *Store) MarkNotified(ctx context.Context, id int32, firstSeenAt time.Time) error {
	if err := s.queries.MarkNotified(ctx, sqlc.MarkNotifiedParams{ID: id, FirstSeenAt: firstSeenAt, NotifiedAt: ptr(time.Now())}); err != nil {
		return fmt.Errorf("mark issue notified: %w", err)
	}
	return nil
}

func ptr[T any](v T) *T { return &v }

func issuesFromRows(rows []sqlc.Issue) []StoredIssue {
	issues := make([]StoredIssue, 0, len(rows))
	for _, row := range rows {
		issues = append(issues, issueFromRow(row))
	}
	return issues
}

func issueFromRow(row sqlc.Issue) StoredIssue {
	return StoredIssue{
		ID: row.ID, Source: IssueSource(row.Source), Scope: row.Scope,
		Issue:       Issue{Subject: row.Subject, Reason: IssueReason(row.Reason), Params: row.Params},
		FirstSeenAt: row.FirstSeenAt, DismissedAt: row.DismissedAt, NotifiedAt: row.NotifiedAt,
	}
}
