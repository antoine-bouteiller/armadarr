package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

// DeleteIssueFile removes the file a library.scan issue reports as unexpected or ambiguous,
// then drops that issue.
func (l *Library) DeleteIssueFile(ctx context.Context, issueID int32) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	issues, err := l.taskStore.ListIssues(ctx, true)
	if err != nil {
		return err
	}
	var issue tasks.StoredIssue
	for _, stored := range issues {
		if stored.ID == issueID {
			issue = stored
		}
	}
	if issue.ID == 0 {
		return fmt.Errorf("%w: issue %d", ErrNotFound, issueID)
	}
	if issue.Source != scanTaskName || (issue.Reason != "unexpected_file" && issue.Reason != "ambiguous") {
		return fmt.Errorf("%w: issue %d does not report a file", ErrFailedPrecondition, issueID)
	}
	rootID, ok := strings.CutSuffix(issue.Scope, "/titles")
	id, err := strconv.ParseInt(rootID, 10, 32)
	if !ok || err != nil {
		return fmt.Errorf("%w: issue %d has no root folder scope", ErrFailedPrecondition, issueID)
	}
	root, err := l.store.readRootFolderWithCount(ctx, int32(id))
	if err != nil {
		return err
	}
	path := issue.Subject
	if filepath.Clean(path) != path || !pathBelow(root.Path, path) {
		return fmt.Errorf("%w: %q is outside root %q", ErrFailedPrecondition, path, root.Path)
	}
	if err := l.checkPublication(ctx, root.ID, publicationTitle(root.Path, path)); err != nil {
		return err
	}
	catalogued, err := l.store.queries.LibraryFileCatalogued(ctx, path)
	if err != nil {
		return err
	}
	if catalogued {
		return fmt.Errorf("%w: %q is catalogued", ErrFailedPrecondition, path)
	}
	dir := listRootOnDisk(root).open()
	if dir == nil {
		return fmt.Errorf("%w: %q", ErrRootUnavailable, root.Path)
	}
	defer dir.Close()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := removeInventoryFile(dir, path); err != nil {
		return fmt.Errorf("remove %q: %w", path, err)
	}
	ctx = context.WithoutCancel(ctx)
	var retained []tasks.Issue
	for _, stored := range issues {
		if stored.Source == scanTaskName && stored.Scope == issue.Scope && stored.ID != issue.ID {
			retained = append(retained, stored.Issue)
		}
	}
	err = l.taskStore.Reporter(scanTaskName).Reconcile(ctx, issue.Scope, retained)
	// A scan already running may have listed the file before it was removed.
	if l.scanJob != nil {
		l.scanJob.Request()
	}
	return err
}

// removeInventoryFile removes a regular file within the scan inventory. An absent file counts as removed.
func removeInventoryFile(root *os.Root, path string) error {
	parent, name := root, filepath.Base(path)
	if filepath.Dir(path) != root.Name() {
		var err error
		parent, name, err = openScanFileParent(root, path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		defer parent.Close()
	}
	info, err := parent.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: not a regular file", ErrFailedPrecondition)
	}
	err = parent.Remove(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
