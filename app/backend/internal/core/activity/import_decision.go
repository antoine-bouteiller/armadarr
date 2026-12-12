package activity

import (
	"context"
	"errors"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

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
	var id int32
	err := locked.s.pool.QueryRow(ctx, `SELECT l.client_id FROM activity_links l WHERE `+liveImportLink,
		locked.id, link.ItemID, link.LinkedAt).Scan(&id)
	return importRowError(err)
}

// ImportIssues reads current issues, including dismissed ones: dismissal is not a retry.
func (locked *Locked) ImportIssues(ctx context.Context, session uuid.UUID, link Link) ([]ImportIssue, error) {
	if err := locked.checkCurrentImport(ctx, session, link); err != nil {
		return nil, err
	}
	rows, err := locked.s.pool.Query(ctx, `SELECT id, subject, reason, params FROM issues
WHERE source='downloads.import' AND scope=$1 ORDER BY subject`, locked.importScope(link.ItemID))
	if err != nil {
		return nil, safe(err)
	}
	issues, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ImportIssue, error) {
		var issue ImportIssue
		err := row.Scan(&issue.ID, &issue.Subject, &issue.Reason, &issue.Params)
		return issue, err
	})
	return issues, safe(err)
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
	rows, err := locked.s.pool.Query(ctx, `
SELECT a.file, coalesce(l.movie_id,0), coalesce(l.series_id,0), coalesce(a.episode_id,0)
FROM activity_links l LEFT JOIN import_assignments a USING (client_id,item_id)
WHERE `+liveImportLink, locked.id, link.ItemID, link.LinkedAt)
	if err != nil {
		return nil, safe(err)
	}
	defer rows.Close()
	assignments := make(map[string]ImportTarget)
	found := false
	for rows.Next() {
		found = true
		var file *string
		var target ImportTarget
		if err := rows.Scan(&file, &target.MovieID, &target.SeriesID, &target.EpisodeID); err != nil {
			return nil, safe(err)
		}
		if file != nil {
			assignments[*file] = target
		}
	}
	if err := rows.Err(); err != nil {
		return nil, safe(err)
	}
	if !found {
		return nil, ErrConflict
	}
	return assignments, nil
}

// AssignImportFile stores an operator's match for this issue instance. Before acquiring the
// client gate, the caller must verify file is a listed video in the expected session's manifest.
func (locked *Locked) AssignImportFile(ctx context.Context, session uuid.UUID, link Link, issueID int32, file string, target ImportTarget) error {
	args, err := locked.importArgs(session, link, target)
	if err != nil {
		return err
	}
	if file == "" {
		return ErrConflict
	}
	tag, err := locked.s.pool.Exec(ctx, `
INSERT INTO import_assignments (client_id, item_id, file, episode_id)
SELECT l.client_id, l.item_id, i.subject, nullif($6,0)
FROM activity_links l JOIN issues i ON i.scope=$7
WHERE `+liveImportLink+` AND `+eligibleImportTarget+`
  AND i.source='downloads.import' AND i.id=$8 AND i.subject=$9 AND i.reason IN ('unmatched_file','ambiguous')
ON CONFLICT (client_id,item_id,file) DO UPDATE SET episode_id=excluded.episode_id
WHERE import_assignments.episode_id IS NOT DISTINCT FROM excluded.episode_id`,
		append(args, locked.importScope(link.ItemID), issueID, file)...)
	if err == nil && tag.RowsAffected() != 1 {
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
	var file string
	err := locked.s.pool.QueryRow(ctx, `
SELECT i.subject FROM activity_links l JOIN issues i ON i.scope=$4
WHERE `+liveImportLink+` AND i.source='downloads.import' AND i.id=$5 AND i.reason IN ('transcode_failed','import_failed','import_file_failed')`,
		locked.id, link.ItemID, link.LinkedAt, locked.importScope(link.ItemID), issueID).Scan(&file)
	return file, importRowError(err)
}
