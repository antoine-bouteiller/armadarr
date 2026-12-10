package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/jackc/pgx/v5"
)

// FileIdentity distinguishes a changed inode even when its size and timestamp match.
type FileIdentity struct {
	Device, Inode      uint64
	SizeBytes, MTimeNS int64
}

// IdentifyFile returns the identity of a stat from an open file or confined lstat.
func IdentifyFile(info fs.FileInfo) FileIdentity {
	stat := info.Sys().(*syscall.Stat_t)
	return FileIdentity{uint64(stat.Dev), stat.Ino, info.Size(), info.ModTime().UnixNano()} //nolint:gosec,unconvert // dev_t is an opaque bit pattern, int32 on Darwin and uint64 on Linux.
}

type publicationRename struct {
	From, To string
	Identity FileIdentity
}
type publicationManifest struct {
	RootDevice, RootInode uint64
	TitleDir              string
	WorkDirs              []string
	Backups, Installs     []publicationRename
}

// Publication owns one private staging directory. Finish or Discard it after closing
// all scratch files. Its callbacks must not acquire the catalog lock again.
type Publication struct {
	library    *Library
	id         int32
	registered RootFolder
	stage      *os.Root
}

// Stage is the only directory to which preparation may write. The publication closes it.
func (operation *Publication) Stage() *os.Root { return operation.stage }

func publicationDir(id int32) string {
	return filepath.Join(".armadarr", strconv.FormatInt(int64(id), 10))
}

// BeginPublication reserves a catalogued title before any scratch is created; preparation
// then runs without the catalog lock. titleDir is a direct child of the registered root.
func (l *Library) BeginPublication(ctx context.Context, rootID int32, titleDir string) (*Publication, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !directName(titleDir) || ignoredScanName(titleDir) {
		return nil, fmt.Errorf("%w: invalid title directory %q", ErrInvalidArgument, titleDir)
	}
	registered, err := l.store.readRootFolder(ctx, rootID)
	if err != nil {
		return nil, err
	}
	if err = l.checkPublication(ctx, rootID, titleDir); err != nil {
		return nil, err
	}
	title, err := l.store.findScanTitle(ctx, registered.Kind, filepath.Join(registered.Path, titleDir), 0)
	if err != nil {
		return nil, err
	}
	if title.id == 0 {
		return nil, fmt.Errorf("%w: title %q", ErrNotFound, titleDir)
	}
	root, err := openScanRoot(registered.Path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir, err := openScanDir(root, titleDir)
	if err != nil {
		return nil, err
	}
	_ = dir.Close()
	info, err := root.Stat(".")
	if err != nil {
		return nil, err
	}
	identity := IdentifyFile(info)
	matches, err := l.matchesPublicationMount(ctx, registered.ID, identity)
	if err != nil {
		return nil, err
	}
	if !matches {
		return nil, fmt.Errorf("%w: mount identity changed for %q", ErrRootUnavailable, registered.Path)
	}
	operation := &Publication{library: l, registered: registered}
	manifest := publicationManifest{RootDevice: identity.Device, RootInode: identity.Inode, TitleDir: titleDir}
	err = pgx.BeginFunc(ctx, l.store.pool, func(transaction pgx.Tx) error {
		if err := transaction.QueryRow(ctx, `INSERT INTO file_publications(root_folder_id,manifest) VALUES($1,'{}') RETURNING id`, registered.ID).Scan(&operation.id); err != nil {
			return err
		}
		work := publicationDir(operation.id)
		manifest.WorkDirs = []string{work}
		if _, err := root.Lstat(work); err == nil {
			return fmt.Errorf("scratch directory %q already exists", work)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return setPublicationPhase(ctx, transaction, operation.id, "staging", manifest)
	})
	if err != nil {
		return nil, err
	}
	// Until our private mkdir succeeds, we own only the reservation. In
	// particular, an occupant that won the mkdir race must not be discarded.
	releaseReservation := func(cause error) error {
		_, err := l.store.pool.Exec(context.WithoutCancel(ctx), `DELETE FROM file_publications WHERE id=$1 AND phase='staging'`, operation.id)
		return errors.Join(cause, err)
	}
	if err = root.Mkdir(".armadarr", 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, releaseReservation(err)
	}
	base, err := openScanDir(root, ".armadarr")
	if err != nil {
		return nil, releaseReservation(err)
	}
	defer base.Close()
	name := filepath.Base(publicationDir(operation.id))
	if err = base.Mkdir(name, 0o700); err != nil {
		return nil, releaseReservation(err)
	}
	work, err := openScanDir(base, name)
	if err != nil {
		// The mkdir succeeded but we cannot identify the directory. Keep the journal.
		return nil, err
	}
	defer work.Close()
	if err = work.Mkdir("stage", 0o700); err == nil {
		operation.stage, err = openScanDir(work, "stage")
	}
	if err != nil {
		// No preparer has received this stage. Never recursively discard what
		// might instead be an occupant that caused the failure.
		if rollbackErr := removeEmptyWork(base, name, work); rollbackErr != nil {
			return nil, errors.Join(err, rollbackErr)
		}
		if syncErr := errors.Join(syncDir(base), syncDir(root)); syncErr != nil {
			return nil, errors.Join(err, syncErr)
		}
		return nil, releaseReservation(err)
	}
	return operation, nil
}

func removeEmptyWork(base *os.Root, name string, work *os.Root) error {
	owned, err := work.Stat(".")
	if err != nil {
		return err
	}
	current, err := base.Lstat(name)
	if err != nil {
		return err
	}
	if !os.SameFile(owned, current) {
		return fmt.Errorf("work directory %q changed before cleanup", name)
	}
	return base.Remove(name) // Fails closed if it contains a stage or any other entry.
}

func (l *Library) hasPublication(ctx context.Context, rootID int32, titleDir string) (bool, error) {
	var present bool
	err := l.store.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM file_publications WHERE root_folder_id=$1 AND ($2='' OR manifest::jsonb->>'TitleDir'=$2))`, rootID, titleDir).Scan(&present)
	return present, err
}

func (l *Library) checkPublication(ctx context.Context, rootID int32, titleDir string) error {
	present, err := l.hasPublication(ctx, rootID, titleDir)
	if err == nil && present {
		return fmt.Errorf("%w: publication pending in root %d %q", ErrFailedPrecondition, rootID, titleDir)
	}
	return err
}

func setPublicationPhase(ctx context.Context, transaction pgx.Tx, id int32, phase string, manifest publicationManifest) error {
	b, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	tag, err := transaction.Exec(ctx, `UPDATE file_publications SET manifest=$1,phase=$2 WHERE id=$3`, string(b), phase, id)
	if err == nil && tag.RowsAffected() != 1 {
		return fmt.Errorf("publication %d disappeared", id)
	}
	return err
}

// lockPublication waits out a commit with an unknown outcome before deciding which
// filesystem changes to undo. A plain snapshot read could still see 'prepared'.
func lockPublication(ctx context.Context, transaction pgx.Tx, id int32) (string, publicationManifest, error) {
	var phase, raw string
	var manifest publicationManifest
	err := transaction.QueryRow(ctx, `SELECT phase,manifest FROM file_publications WHERE id=$1 FOR UPDATE`, id).Scan(&phase, &raw)
	if err == nil {
		err = json.Unmarshal([]byte(raw), &manifest)
	}
	return phase, manifest, err
}

func openPublicationRoot(registered RootFolder, manifest publicationManifest) (*os.Root, error) {
	root, err := openScanRoot(registered.Path)
	if err == nil {
		var info fs.FileInfo
		info, err = root.Stat(".")
		if err == nil {
			i := IdentifyFile(info)
			if i.Device == manifest.RootDevice && i.Inode == manifest.RootInode {
				return root, nil
			}
			err = errors.New("registered mount identity changed")
		}
		_ = root.Close()
	}
	return nil, fmt.Errorf("%w: %s: %w", ErrRootUnavailable, registered.Path, err)
}

func removeWork(root *os.Root, id int32, manifest publicationManifest, committed bool) error {
	work := publicationDir(id)
	if len(manifest.WorkDirs) != 1 || manifest.WorkDirs[0] != work {
		return fmt.Errorf("unexpected work directories for publication %d", id)
	}
	base, err := openScanDir(root, ".armadarr")
	if errors.Is(err, fs.ErrNotExist) {
		return syncDir(root)
	}
	if err != nil {
		return err
	}
	defer base.Close()
	name := filepath.Base(work)
	opDir, err := openScanDir(base, name)
	if err == nil {
		defer opDir.Close()
		// Scratch belongs to the preparer, but only successfully retired files are
		// ours among its siblings. Never recursively delete an unexpected backup.
		if committed {
			for _, step := range manifest.Backups {
				backup := filepath.Base(step.To)
				info, err := opDir.Lstat(backup)
				if errors.Is(err, fs.ErrNotExist) {
					continue
				}
				if err != nil {
					return err
				}
				if !info.Mode().IsRegular() || IdentifyFile(info) != step.Identity {
					return fmt.Errorf("backup %q changed before cleanup", backup)
				}
				if err := opDir.Remove(backup); err != nil {
					return err
				}
			}
		}
		if err = opDir.RemoveAll("stage"); err != nil {
			return err
		}
		if err = syncDir(opDir); err != nil {
			return err
		}
		if err = base.Remove(name); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return errors.Join(syncDir(base), syncDir(root))
}

func syncDir(dir *os.Root) error {
	f, err := dir.Open(".")
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// Discard abandons staging, never an installed or uncertain publication. Safe to
// defer after BeginPublication; Finish owns recovery once it starts.
func (operation *Publication) Discard(ctx context.Context) error {
	l := operation.library
	l.mu.Lock()
	defer l.mu.Unlock()
	if operation.stage == nil {
		return nil
	}
	operation.closeStage()
	return operation.discard(ctx)
}
func (operation *Publication) closeStage() { _ = operation.stage.Close(); operation.stage = nil }
func (operation *Publication) discard(ctx context.Context) error {
	return pgx.BeginFunc(ctx, operation.library.store.pool, func(transaction pgx.Tx) error {
		phase, manifest, err := lockPublication(ctx, transaction, operation.id)
		if err != nil {
			return err
		}
		if phase != "staging" {
			return fmt.Errorf("%w: cannot discard %s", ErrFailedPrecondition, phase)
		}
		root, err := openPublicationRoot(operation.registered, manifest)
		if err != nil {
			return err
		}
		defer root.Close()
		if err = removeWork(root, operation.id, manifest, false); err != nil {
			return &publicationConflict{manifest.TitleDir, err}
		}
		_, err = transaction.Exec(ctx, `DELETE FROM file_publications WHERE id=$1`, operation.id)
		return err
	})
}
