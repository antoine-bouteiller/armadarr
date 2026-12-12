package library

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

// RecoverPublications must run at startup before starting any workers or accepting
// RPCs. Unavailable mounts and conflicts stay guarded for the next recovery. A
// database failure prevents startup: it is not evidence about the filesystem.
func (l *Library) RecoverPublications(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	rows, err := l.store.pool.Query(ctx, `SELECT p.id,r.id,r.media_kind,r.path FROM file_publications p JOIN root_folders r ON r.id=p.root_folder_id ORDER BY p.id`)
	if err != nil {
		return err
	}
	pending, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Publication, error) {
		operation := Publication{library: l}
		err := row.Scan(&operation.id, &operation.registered.ID, &operation.registered.Kind, &operation.registered.Path)
		return operation, err
	})
	if err != nil {
		return err
	}
	reporter := l.taskStore.Reporter(scanTaskName)
	roots := map[int32][]tasks.Issue{}
	for _, operation := range pending {
		registered := operation.registered
		if _, seen := roots[registered.ID]; !seen {
			roots[registered.ID] = nil
		}
		_, err := operation.settle(ctx, nativeDisk())
		var blocked *publicationConflict
		switch {
		case errors.Is(err, ErrRootUnavailable):
			roots[registered.ID] = []tasks.Issue{unreadableRootIssue(registered.Path, err)}
		case errors.As(err, &blocked):
			prior, err := l.taskStore.ListIssues(ctx, true)
			if err != nil {
				return err
			}
			scope := scanTitlesScope(registered.ID)
			issues := scanIssues{}
			for _, issue := range prior {
				if issue.Source == scanTaskName && issue.Scope == scope {
					issues[issue.Subject] = issue.Issue
				}
			}
			issues.set(filepath.Join(registered.Path, blocked.title), reasonPublicationRecoveryBlocked, map[string]string{"error": blocked.err.Error()})
			if err := reporter.Reconcile(ctx, scope, issues.ordered()); err != nil {
				return err
			}
		case err != nil:
			return fmt.Errorf("recover publication %d: %w", operation.id, err)
		}
	}
	for id, issues := range roots {
		if err = reporter.Reconcile(ctx, scanRootScope(id), issues); err != nil {
			return err
		}
	}
	return nil
}

const reasonPublicationRecoveryBlocked tasks.IssueReason = "publication_recovery_blocked"

type publicationConflict struct {
	title string
	err   error
}

func (e *publicationConflict) Error() string {
	return fmt.Sprintf("Publication recovery for %q is blocked: %v", e.title, e.err)
}
func (e *publicationConflict) Unwrap() error { return e.err }

// A nonempty directory on a replacement mount is not proof of availability.
func (l *Library) matchesPublicationMount(ctx context.Context, rootID int32, id FileIdentity) (bool, error) {
	var ok bool
	err := l.store.pool.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM file_publications WHERE root_folder_id=$1 AND ((manifest::jsonb->>'RootDevice') IS DISTINCT FROM $2 OR (manifest::jsonb->>'RootInode') IS DISTINCT FROM $3))`, rootID, strconv.FormatUint(id.Device, 10), strconv.FormatUint(id.Inode, 10)).Scan(&ok)
	return ok, err
}
