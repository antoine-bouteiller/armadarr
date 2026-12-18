package activity

import (
	"context"
	"errors"
	"strconv"

	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

// ImportIssueSource reports one problem per file, scoped to its client and current queue key.
const ImportIssueSource tasks.IssueSource = "downloads.import"

// ImportUnmatchedFile and the other import reasons describe why a file could not be published.
const (
	ImportUnmatchedFile   tasks.IssueReason = "unmatched_file"
	ImportAmbiguous       tasks.IssueReason = "ambiguous"
	ImportMultiEpisode    tasks.IssueReason = "multi_episode_file"
	ImportNotAnUpgrade    tasks.IssueReason = "not_an_upgrade"
	ImportTranscodeFailed tasks.IssueReason = "transcode_failed"
	ImportFailed          tasks.IssueReason = "import_failed"
	ImportFileFailed      tasks.IssueReason = "import_file_failed"
)

// ImportIssue identifies the current issue instance for a manifest file.
type ImportIssue struct {
	ID int32
	tasks.Issue
}

func (locked *Locked) importScope(itemID string) string {
	return strconv.Itoa(int(locked.id)) + "/" + itemID
}

func (locked *Locked) checkCurrentImport(ctx context.Context, session uuid.UUID, link Link) error {
	if err := locked.checkImportSession(session, link); err != nil {
		return err
	}
	_, err := locked.s.queries.CurrentImport(ctx, sqlc.CurrentImportParams{ClientID: locked.id, ItemID: link.ItemID, LinkedAt: link.LinkedAt})
	return importRowError(err)
}

// ImportIssues reads current issues, including dismissed ones: dismissal is not a retry.
func (locked *Locked) ImportIssues(ctx context.Context, session uuid.UUID, link Link) ([]ImportIssue, error) {
	if err := locked.checkCurrentImport(ctx, session, link); err != nil {
		return nil, err
	}
	rows, err := locked.s.queries.ImportIssues(ctx, locked.importScope(link.ItemID))
	if err != nil {
		return nil, safe(err)
	}
	issues := make([]ImportIssue, len(rows))
	for i, row := range rows {
		issues[i] = ImportIssue{ID: row.ID, Issue: tasks.Issue{Subject: row.Subject, Reason: tasks.IssueReason(row.Reason), Params: row.Params}}
	}
	return issues, nil
}

// ReconcileImportIssues replaces the live link's file issues with the results of a pass. Include
// outstanding failure issues for skipped files, even when all effective coverage is credited.
func (locked *Locked) ReconcileImportIssues(ctx context.Context, session uuid.UUID, link Link, issues []tasks.Issue) error {
	if err := locked.checkCurrentImport(ctx, session, link); err != nil {
		return err
	}
	scope := locked.importScope(link.ItemID)
	if err := locked.s.importIssues.Reconcile(ctx, scope, issues); err != nil {
		return safe(err)
	}
	// A catalog deletion can cascade the link even while the client gate is held. If it
	// happened before the reporter committed, don't leave behind the issues we just reported.
	if err := locked.checkCurrentImport(ctx, session, link); err != nil {
		if errors.Is(err, ErrConflict) {
			if cleanup := locked.s.importIssues.Reconcile(ctx, scope, nil); cleanup != nil {
				return safe(cleanup)
			}
		}
		return err
	}
	return nil
}

// ImportAssignments returns target overrides for listed files. They do not bypass other import rules.
func (locked *Locked) ImportAssignments(ctx context.Context, session uuid.UUID, link Link) (map[string]ImportTarget, error) {
	if err := locked.checkImportSession(session, link); err != nil {
		return nil, err
	}
	rows, err := locked.s.queries.ImportAssignments(ctx, sqlc.ImportAssignmentsParams{
		ClientID: locked.id, ItemID: link.ItemID, LinkedAt: link.LinkedAt,
	})
	if err != nil {
		return nil, safe(err)
	}
	if len(rows) == 0 {
		return nil, ErrConflict
	}
	assignments := make(map[string]ImportTarget)
	for _, row := range rows {
		if row.File != nil {
			assignments[*row.File] = ImportTarget{MovieID: row.MovieID, SeriesID: row.SeriesID, EpisodeID: row.EpisodeID}
		}
	}
	return assignments, nil
}

// AssignImportFile stores an operator's match for this issue instance. Before acquiring the
// client gate, the caller must verify file is a listed video in the expected session's manifest.
func (locked *Locked) AssignImportFile(ctx context.Context, session uuid.UUID, link Link, issueID int32, file string, target ImportTarget) error {
	if err := locked.checkImportSession(session, link); err != nil {
		return err
	}
	if file == "" {
		return ErrConflict
	}
	count, err := locked.s.queries.AssignImportFile(ctx, sqlc.AssignImportFileParams{
		ClientID: locked.id, ItemID: link.ItemID, LinkedAt: link.LinkedAt,
		MovieID: target.MovieID, SeriesID: target.SeriesID, EpisodeID: target.EpisodeID,
		Scope: locked.importScope(link.ItemID), IssueID: issueID, File: file,
	})
	if err == nil && count != 1 {
		return ErrConflict
	}
	return safe(err)
}

// RetryImportFile authorizes one pass to skip the failure hold for the returned file. Keep the
// issue until the pass reconciles it; recheck this ID under the gate if the pass runs later.
func (locked *Locked) RetryImportFile(ctx context.Context, session uuid.UUID, link Link, issueID int32) (string, error) {
	if err := locked.checkImportSession(session, link); err != nil {
		return "", err
	}
	file, err := locked.s.queries.RetryImportFile(ctx, sqlc.RetryImportFileParams{
		ClientID: locked.id, ItemID: link.ItemID, LinkedAt: link.LinkedAt, Scope: locked.importScope(link.ItemID), IssueID: issueID,
	})
	return file, importRowError(err)
}
