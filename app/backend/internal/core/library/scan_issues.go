package library

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

// clearAbsentRemovalIssues runs under the library lock after a complete read (or a confirmed
// absent title folder). Only reconcile scopes that need a change; preserve current unrelated
// issues in the scope, including those written since the scan started.
func (l *Library) clearAbsentRemovalIssues(ctx context.Context, root *os.Root, title scanTitle, path string, pending map[string]bool) error {
	if title.kind != MediaSeries {
		return nil
	}
	scope := (refreshTitleID{kind: title.kind, id: title.id}).scope()
	if pending != nil && !pending[scope] {
		return nil
	}
	current, err := l.taskStore.ListIssues(ctx, true)
	if err != nil {
		return err
	}
	var retained []tasks.Issue
	changed := false
	for _, issue := range current {
		if issue.Source != removeSeasonIssueSource || issue.Scope != scope {
			continue
		}
		if issue.Reason == "season_delete_failed" && pathBelow(path, issue.Subject) && absentScanFile(root, issue.Subject) {
			changed = true
			continue
		}
		retained = append(retained, issue.Issue)
	}
	if !changed {
		return nil
	}
	return l.removeSeasonReporter.Reconcile(ctx, scope, retained)
}

func absentScanFile(root *os.Root, path string) bool {
	if root == nil { // caller confirmed the entire title folder absent
		return true
	}
	parent, name, err := openScanFileParent(root, path)
	if err != nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	defer parent.Close()
	_, err = parent.Lstat(name)
	return errors.Is(err, fs.ErrNotExist)
}

func publicationTitle(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	title, _, _ := strings.Cut(rel, "/")
	return title
}

func (l *Library) skipPublicationTitle(ctx context.Context, root *scanRootListing, name string) (bool, error) {
	reserved, err := l.hasPublication(ctx, root.root.ID, name)
	if reserved {
		if root.reserved == nil {
			root.reserved = map[string]bool{}
		}
		root.reserved[name] = true
	}
	return reserved, err
}
