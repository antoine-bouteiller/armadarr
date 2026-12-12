package library

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

func (l *Library) probeScannedFiles(ctx context.Context, root *scanRootListing, probes []scanProbe, issues scanIssues) error {
	if l.prober == nil {
		return nil
	}
	for _, target := range probes {
		if err := l.probeScannedFile(ctx, root, target, issues); err != nil {
			return err
		}
	}
	return nil
}

func (l *Library) probeScannedFile(ctx context.Context, root *scanRootListing, target scanProbe, issues scanIssues) error {
	l.probeMu.Lock()
	defer l.probeMu.Unlock()
	l.mu.Lock()
	file, err := l.openScanProbe(ctx, root, target)
	l.mu.Unlock()
	if err != nil || file == nil {
		return err
	}
	probeCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	snapshot, probeErr := l.prober.Probe(probeCtx, file)
	cancel()
	_ = file.Close()
	if err := ctx.Err(); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	current, err := l.openScanProbe(ctx, root, target)
	if err != nil || current == nil {
		return err
	}
	_ = current.Close()
	if probeErr != nil {
		issues.set(target.file.path, "probe_failed", map[string]string{"error": probeErr.Error()})
		return nil
	}
	snapshotJSON, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("encode probe for %q: %w", target.file.path, err)
	}
	return l.store.saveScanProbe(ctx, target, string(snapshotJSON))
}

func (l *Library) openScanProbe(ctx context.Context, root *scanRootListing, target scanProbe) (*os.File, error) {
	registered, err := l.rootStillRegistered(ctx, root.root)
	if err != nil || !registered {
		return nil, err
	}
	reserved, err := l.hasPublication(ctx, root.root.ID, publicationTitle(root.root.Path, target.file.path))
	if err != nil || reserved {
		return nil, err
	}
	pending, err := l.store.scanProbePending(ctx, target)
	if err != nil || !pending {
		return nil, err
	}
	dir := root.open()
	if dir == nil {
		return nil, nil
	}
	defer dir.Close()
	parent, name, err := openScanFileParent(dir, target.file.path)
	if err != nil {
		return nil, nil
	}
	defer parent.Close()
	file, err := parent.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil
	}
	current, err := file.Stat()
	if err != nil || !sameScanFile(target.file.info, current) {
		_ = file.Close()
		return nil, nil
	}
	return file, nil
}

// openScanFileParent confines paths to a title folder or one of its direct subfolders.
// It never follows symlink components. The caller owns the returned parent handle.
func openScanFileParent(root *os.Root, path string) (*os.Root, string, error) {
	parentPath, name := filepath.Dir(path), filepath.Base(path)
	if !pathBelow(root.Name(), parentPath) || !directName(name) {
		return nil, "", fmt.Errorf("not a library file: %q", path)
	}
	grandparent := filepath.Dir(parentPath)
	if grandparent == root.Name() {
		parent, err := openScanDir(root, filepath.Base(parentPath))
		return parent, name, err
	}
	if filepath.Dir(grandparent) != root.Name() || plexExtras(filepath.Base(parentPath)) {
		return nil, "", fmt.Errorf("path is outside the library inventory: %q", path)
	}
	title, err := openScanDir(root, filepath.Base(grandparent))
	if err != nil {
		return nil, "", err
	}
	defer title.Close()
	parent, err := openScanDir(title, filepath.Base(parentPath))
	return parent, name, err
}
