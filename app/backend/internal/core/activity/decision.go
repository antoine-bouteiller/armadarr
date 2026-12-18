package activity

import (
	"context"
	"strconv"

	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity/internal/sqlc"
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
	allowed := make([]string, len(reasons))
	for i, reason := range reasons {
		allowed[i] = string(reason)
	}
	exists, err := locked.s.queries.DecisionIssueExists(ctx, sqlc.DecisionIssueExistsParams{
		IssueID: issueID, Scope: strconv.Itoa(int(locked.id)), Subject: itemID, Reasons: allowed,
	})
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
func (locked *Locked) refreshAmbiguityDecisions(ctx context.Context, queries *sqlc.Queries, items []Item) error {
	if len(items) == 0 {
		return nil
	}
	subjects := make([]string, 0, len(items))
	names := make([]string, 0, len(items))
	for _, item := range items {
		subjects = append(subjects, item.ID)
		names = append(names, item.Name)
	}
	return queries.RefreshAmbiguityDecisions(ctx, sqlc.RefreshAmbiguityDecisionsParams{
		Scope: strconv.Itoa(int(locked.id)), Subjects: subjects, Names: names,
	})
}

// The generic issue reporter reuses rows by subject. Retire any previous ID before committing
// a new decision at that key, even if a previous issue report failed and left the old row behind.
func (locked *Locked) retireDecisionIssues(ctx context.Context, queries *sqlc.Queries, items []string) error {
	if len(items) == 0 {
		return nil
	}
	return queries.RetireDecisionIssues(ctx, sqlc.RetireDecisionIssuesParams{Scope: strconv.Itoa(int(locked.id)), Subjects: items})
}
