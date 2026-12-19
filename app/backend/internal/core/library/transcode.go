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

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library/internal/sqlc"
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

func readTranscodeFile(row sqlc.ReadTranscodeFileRow) TranscodeFile {
	return TranscodeFile{
		ID: row.ID, Path: row.Path, size: row.SizeBytes, modified: row.ModifiedAt.Time, MediaInfo: row.MediaInfo,
		Original: row.OriginalLanguage, titlePath: row.TitlePath, RootID: row.RootID, rootPath: row.RootPath,
	}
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
	rows, err := l.store.queries.ListTranscodeFiles(ctx)
	if err != nil {
		return nil, err
	}
	var result []TranscodeFile
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		candidate := readTranscodeFile(sqlc.ReadTranscodeFileRow(row))
		info, err := candidate.stat()
		if err != nil || info.Size() != candidate.size || !info.ModTime().Truncate(time.Microsecond).Equal(candidate.modified) {
			continue
		}
		candidate.Identity, candidate.Languages = IdentifyFile(info), langs
		result = append(result, candidate)
	}
	return result, nil
}

// checkTranscodeRow runs with the catalog lock held. A NULL snapshot, moved
// title, different original language or new settings invalidate the admission.
func (l *Library) checkTranscodeRow(ctx context.Context, candidate TranscodeFile) error {
	row, err := l.store.queries.ReadTranscodeFile(ctx, candidate.ID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	current := readTranscodeFile(row)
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

// RecordTranscodeDecision stores whether discovery still expects a rewrite of the
// observed file. An obsolete observation writes nothing.
func (l *Library) RecordTranscodeDecision(ctx context.Context, candidate TranscodeFile, pending bool) error {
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
	return l.store.queries.SetTranscodePending(ctx, sqlc.SetTranscodePendingParams{FileID: candidate.ID, Pending: pending})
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
	exists, err := l.store.queries.MediaFileExists(ctx, id)
	if err != nil {
		return err
	}
	return record(exists)
}
