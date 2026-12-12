package activity

import (
	"context"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

const (
	ambiguousDownload          tasks.IssueReason = "ambiguous_download"
	pendingRemoval             tasks.IssueReason = "pending_removal"
	pendingRemovalWithEpisodes tasks.IssueReason = "pending_removal_with_episodes"
)

// ConfirmIssue binds the decision to the ambiguity that the operator saw. Hold the client gate.
func (locked *Locked) ConfirmIssue(ctx context.Context, session uuid.UUID, itemID string, issueID int32, media Media) error {
	if err := locked.checkDecisionIssue(ctx, itemID, issueID, ambiguousDownload); err != nil {
		return err
	}
	return locked.Confirm(ctx, session, itemID, media)
}

// ResolveRemovalIssue binds the choice to the pending removal the operator saw. Hold the client gate.
func (locked *Locked) ResolveRemovalIssue(ctx context.Context, session uuid.UUID, itemID string, issueID int32, blocklist bool) error {
	if err := locked.checkDecisionIssue(ctx, itemID, issueID, pendingRemoval, pendingRemovalWithEpisodes); err != nil {
		return err
	}
	return locked.ResolveRemoval(ctx, session, itemID, blocklist)
}

func (locked *Locked) checkDecisionIssue(ctx context.Context, itemID string, issueID int32, reasons ...tasks.IssueReason) error {
	var exists bool
	err := locked.s.pool.QueryRow(ctx, `SELECT EXISTS (
		SELECT FROM issues WHERE id=$1 AND source='downloads.activity' AND scope=$2 AND subject=$3 AND reason=ANY($4::text[]::issue_reason[])
	)`, issueID, strconv.Itoa(int(locked.id)), itemID, reasons).Scan(&exists)
	if err != nil {
		return safe(err)
	}
	if !exists {
		return ErrConflict
	}
	return nil
}

func ambiguousIssue(item Item) tasks.Issue {
	return tasks.Issue{Subject: item.ID, Reason: ambiguousDownload, Params: map[string]string{"name": item.Name}}
}

// A new session invalidates decisions based on the previous observation. Refresh the IDs,
// but keep first-seen, dismissal and notification for the same reported ambiguity.
func (locked *Locked) refreshAmbiguityDecisions(ctx context.Context, transaction pgx.Tx, items []Item) error {
	if len(items) == 0 {
		return nil
	}
	subjects := make([]string, 0, len(items))
	names := make([]string, 0, len(items))
	for _, item := range items {
		subjects = append(subjects, item.ID)
		names = append(names, item.Name)
	}
	_, err := transaction.Exec(ctx, `
WITH matching AS (
    SELECT i.id, i.reason='ambiguous_download' AND i.params=jsonb_build_object('name', incoming.name) AS continuing
    FROM issues i
    JOIN unnest($2::text[], $3::text[]) AS incoming(subject, name) ON i.subject=incoming.subject
    WHERE i.source='downloads.activity' AND i.scope=$1
), retired AS (
    DELETE FROM issues i USING matching m WHERE i.id=m.id AND NOT m.continuing
)
UPDATE issues i SET id=DEFAULT FROM matching m WHERE i.id=m.id AND m.continuing`, strconv.Itoa(int(locked.id)), subjects, names)
	return err
}

// The generic issue reporter reuses rows by subject. Retire any previous ID before committing
// a new decision at that key, even if a previous issue report failed and left the old row behind.
func (locked *Locked) retireDecisionIssues(ctx context.Context, tx pgx.Tx, items []string) error {
	if len(items) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `DELETE FROM issues WHERE source='downloads.activity' AND scope=$1 AND subject=ANY($2)`, strconv.Itoa(int(locked.id)), items)
	return err
}
