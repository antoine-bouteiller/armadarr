package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
)

// TranscodeFile is a catalog observation. Identity keeps disk precision; the row
// itself contains only the microsecond timestamp stored by the scanner.
type TranscodeFile struct {
	ID, RootID                int32
	Path, Original, MediaInfo string
	Languages                 Languages
	Identity                  FileIdentity
	rootPath, titlePath       string
	size                      int64
	modified                  time.Time
}

// TitleDir names the direct title folder to reserve for publication.
func (f TranscodeFile) TitleDir() string { return filepath.Base(f.titlePath) }

const transcodeFilesSQL = `SELECT f.id,f.path,f.size_bytes,f.modified_at,f.media_info,
 COALESCE(m.original_language_override,m.original_language,s.original_language_override,s.original_language), COALESCE(m.path,s.path),r.id,r.path
 FROM media_files f
 LEFT JOIN movies m ON m.id=f.movie_id LEFT JOIN series s ON s.id=f.series_id
 JOIN root_folders r ON regexp_replace(COALESCE(m.path,s.path), '/[^/]+$', '')=rtrim(r.path,'/')
 AND ((m.id IS NOT NULL AND r.media_kind='movie') OR (s.id IS NOT NULL AND r.media_kind='series'))
 WHERE f.media_info IS NOT NULL`

func readTranscodeFile(row pgx.Row) (TranscodeFile, error) {
	var f TranscodeFile
	err := row.Scan(&f.ID, &f.Path, &f.size, &f.modified, &f.MediaInfo, &f.Original, &f.titlePath, &f.RootID, &f.rootPath)
	return f, err
}

// parent pins the file's containing directory without following links, and never
// permits a catalog path in another title under the same registered root.
func (f TranscodeFile) parent() (*os.Root, string, error) {
	if filepath.Clean(f.Path) != f.Path || !pathBelow(f.titlePath, f.Path) || ignoredScanName(f.TitleDir()) || ignoredScanName(filepath.Base(f.Path)) {
		return nil, "", fmt.Errorf("invalid catalog file path %q", f.Path)
	}
	root, err := openScanRoot(f.rootPath)
	if err != nil {
		return nil, "", err
	}
	defer root.Close()
	return openScanFileParent(root, f.Path)
}

func (f TranscodeFile) stat() (fs.FileInfo, error) {
	parent, name, err := f.parent()
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	info, err := parent.Lstat(name)
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("not a regular file: %q", f.Path)
	}
	return info, err
}

// TranscodeCandidates reads stored snapshots once per file, never per episode.
// Unavailable, changed and unprobed files are the scanner's responsibility.
func (l *Library) TranscodeCandidates(ctx context.Context) ([]TranscodeFile, error) {
	langs, err := l.Languages(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := l.store.pool.Query(ctx, transcodeFilesSQL+` ORDER BY f.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []TranscodeFile
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		candidate, err := readTranscodeFile(rows)
		if err != nil {
			return nil, err
		}
		info, err := candidate.stat()
		if err != nil || info.Size() != candidate.size || !info.ModTime().Truncate(time.Microsecond).Equal(candidate.modified) {
			continue
		}
		candidate.Identity, candidate.Languages = IdentifyFile(info), langs
		result = append(result, candidate)
	}
	return result, rows.Err()
}

// checkTranscodeRow runs with the catalog lock held. A NULL snapshot, moved
// title, different original language or new settings invalidate the admission.
func (l *Library) checkTranscodeRow(ctx context.Context, candidate TranscodeFile) error {
	current, err := readTranscodeFile(l.store.pool.QueryRow(ctx, transcodeFilesSQL+` AND f.id=$1`, candidate.ID))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil && current.Path == candidate.Path && current.RootID == candidate.RootID &&
		current.rootPath == candidate.rootPath && current.titlePath == candidate.titlePath && current.Original == candidate.Original &&
		current.MediaInfo == candidate.MediaInfo && current.size == candidate.size && current.modified.Equal(candidate.modified) {
		langs, err := l.Languages(ctx)
		if err != nil {
			return err
		}
		if langs == candidate.Languages {
			return nil
		}
	}
	return fmt.Errorf("%w: catalog file %d or its language rules changed", ErrFailedPrecondition, candidate.ID)
}

// OpenTranscodeSource opens a queued file only after rechecking the selection.
func (l *Library) OpenTranscodeSource(ctx context.Context, candidate TranscodeFile) (*os.File, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.checkTranscodeRow(ctx, candidate); err != nil {
		return nil, err
	}
	parent, name, err := candidate.parent()
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	source, err := parent.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	info, err := source.Stat()
	if err != nil || !info.Mode().IsRegular() || IdentifyFile(info) != candidate.Identity {
		_ = source.Close()
		return nil, fmt.Errorf("%w: source %q changed", ErrFailedPrecondition, candidate.Path)
	}
	return source, nil
}

// ReconcileTranscodeDecision serializes a discovery decision with the scanner
// and publisher. Never clear/report a scope based on an obsolete observation.
func (l *Library) ReconcileTranscodeDecision(ctx context.Context, candidate TranscodeFile, reconcile func() error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.checkTranscodeRow(ctx, candidate); err != nil {
		if errors.Is(err, ErrFailedPrecondition) {
			return nil
		}
		return err
	}
	info, err := candidate.stat()
	if err != nil || IdentifyFile(info) != candidate.Identity {
		return nil
	}
	return reconcile()
}

// WithTranscodeRow checks existence (including NULL snapshots) under the catalog
// lock, keeping late worker outcomes and stale-scope cleanup ordered with deletes.
func (l *Library) WithTranscodeRow(ctx context.Context, id int32, record func(exists bool) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	var exists bool
	if err := l.store.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM media_files WHERE id=$1)`, id).Scan(&exists); err != nil {
		return err
	}
	return record(exists)
}
