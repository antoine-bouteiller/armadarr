package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

// DeleteTitle removes a title's confirmed folder and then its catalog entry.
func (l *Library) DeleteTitle(ctx context.Context, kind MediaKind, id int32, confirmedPath string) error {
	if kind != MediaMovie && kind != MediaSeries {
		return fmt.Errorf("%w: unknown media kind %q", ErrInvalidArgument, kind)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	title := refreshTitleID{kind: kind, id: id}
	path, err := l.store.readTitlePath(ctx, title)
	if err != nil {
		return err
	}
	if path != confirmedPath {
		return fmt.Errorf("%w: folder for %s changed", ErrFailedPrecondition, title.scope())
	}
	root, name, err := l.store.rootForTitle(ctx, kind, path)
	if err != nil {
		return err
	}
	if err := l.checkPublication(ctx, root.ID, name); err != nil {
		return err
	}
	listing := listRootOnDisk(root)
	dir := listing.open()
	if dir == nil {
		return fmt.Errorf("%w: %q", ErrRootUnavailable, root.Path)
	}
	defer dir.Close()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := removeTitleFolder(dir, listing, name); err != nil {
		return fmt.Errorf("remove title folder %q: %w", path, err)
	}
	ctx = context.WithoutCancel(ctx) // Complete catalog cleanup once the confirmed disk change is made.
	if err := deleteLibraryTitles(ctx, l.store.queries, kind, []int32{id}); err != nil {
		return fmt.Errorf("delete %s: %w", title.scope(), err)
	}
	return l.clearTitleIssues(ctx, title)
}

func removeTitleFolder(root *os.Root, listing *scanRootListing, name string) error {
	info, err := root.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if !listing.confirmsAbsent(name) {
			return errors.New("cannot confirm that the title folder is absent")
		}
		return nil
	case err != nil:
		return err
	case info.Mode()&os.ModeSymlink != 0:
		// Never recurse into a link, regardless of its target.
		err := root.Remove(name)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	case info.IsDir():
		// RemoveAll receives just a direct child name and does not traverse symlinks.
		return root.RemoveAll(name)
	default:
		return errors.New("path is not a directory or symlink")
	}
}

// DeleteRootFolder unregisters a root and its titles without changing the disk.
func (l *Library) DeleteRootFolder(ctx context.Context, id int32) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	root, err := l.store.readRootFolder(ctx, id)
	if err != nil {
		return err
	}
	if err := l.checkPublication(ctx, root.ID, ""); err != nil {
		return err
	}
	titles, err := l.store.listScanTitles(ctx, root)
	if err != nil {
		return err
	}
	ids := make([]int32, 0, len(titles))
	for _, title := range titles {
		ids = append(ids, title.id)
	}
	if err := l.store.withTx(ctx, func(queries *sqlc.Queries) error {
		if err := deleteLibraryTitles(ctx, queries, root.Kind, ids); err != nil {
			return err
		}
		return queries.DeleteLibraryRoot(ctx, root.ID)
	}); err != nil {
		return fmt.Errorf("unregister root %d: %w", id, err)
	}
	ctx = context.WithoutCancel(ctx)
	err = errors.Join(l.clearJobScope(ctx, l.scanJob, scanTaskName, scanRootScope(id)),
		l.clearJobScope(ctx, l.scanJob, scanTaskName, scanTitlesScope(id)))
	for _, title := range titles {
		err = errors.Join(err, l.clearTitleIssues(ctx, refreshTitleID{kind: title.kind, id: title.id}))
	}
	return err
}

func (l *Library) clearJobScope(ctx context.Context, job *tasks.Handle, name tasks.TaskName, scope string) error {
	if job != nil {
		return job.Clear(ctx, scope)
	}
	return l.taskStore.Reporter(tasks.IssueSource(name)).Reconcile(ctx, scope, nil)
}

func (l *Library) clearTitleIssues(ctx context.Context, title refreshTitleID) error {
	scope := title.scope()
	err := errors.Join(l.clearJobScope(ctx, l.refreshJob, refreshTaskName, scope),
		l.taskStore.Reporter("subtitles.search").Reconcile(ctx, scope, nil),
		l.taskStore.Reporter("subtitles.check").Reconcile(ctx, scope, nil))
	if title.kind == MediaSeries {
		err = errors.Join(err, l.removeSeasonReporter.Reconcile(ctx, scope, nil))
	}
	return err
}

func deleteLibraryTitles(ctx context.Context, queries *sqlc.Queries, kind MediaKind, ids []int32) error {
	if len(ids) == 0 {
		return nil
	}
	if kind == MediaMovie {
		return queries.DeleteLibraryMovies(ctx, ids)
	}
	return queries.DeleteLibrarySeries(ctx, ids)
}

func (s *Store) readTitlePath(ctx context.Context, title refreshTitleID) (string, error) {
	path, err := s.queries.ReadTitlePath(ctx, sqlc.ReadTitlePathParams{Kind: sqlc.MediaKind(title.kind), TitleID: title.id})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("%w: %s", ErrNotFound, title.scope())
	}
	return path, err
}

func (s *Store) rootForTitle(ctx context.Context, kind MediaKind, path string) (RootFolder, string, error) {
	roots, err := s.listRootFolders(ctx)
	if err != nil {
		return RootFolder{}, "", err
	}
	name := filepath.Base(path)
	if directName(name) {
		for _, root := range roots {
			if kind == root.Kind && path == filepath.Join(root.Path, name) {
				return root, name, nil
			}
		}
	}
	return RootFolder{}, "", fmt.Errorf("%w: %q is not a direct child of a registered %s root", ErrFailedPrecondition, path, kind)
}
