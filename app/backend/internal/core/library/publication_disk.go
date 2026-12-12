package library

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

// All filesystem mutations are relative to pinned, non-symlink directory handles.
// Neither os.Rename nor an existence check before Rename provides no-replace semantics.
type publicationDisk struct {
	sync   func(*os.File) error
	rename func(*os.File, string, *os.File, string) error
}

func nativeDisk() publicationDisk { return publicationDisk{(*os.File).Sync, renameExclusive} }
func renameExclusive(from *os.File, src string, destination *os.File, dst string) error {
	if !directName(src) || !directName(dst) {
		return errors.New("rename requires direct child names")
	}
	source, err := syscall.BytePtrFromString(src)
	if err != nil {
		return err
	}
	target, err := syscall.BytePtrFromString(dst)
	if err != nil {
		return err
	}
	// Kernel ABI for the three systems shipped by the flake. Fail closed elsewhere.
	var trap, flags uintptr
	switch {
	case runtime.GOOS == "darwin" && runtime.GOARCH == "arm64":
		trap, flags = 488, 4 // renameatx_np, RENAME_EXCL
	case runtime.GOOS == "linux" && runtime.GOARCH == "amd64":
		trap, flags = 316, 1 // renameat2, RENAME_NOREPLACE
	case runtime.GOOS == "linux" && runtime.GOARCH == "arm64":
		trap, flags = 276, 1
	default:
		return errors.New("exclusive rename unavailable on this platform")
	}
	_, _, errno := syscall.Syscall6(trap, from.Fd(), uintptr(unsafe.Pointer(source)), destination.Fd(), uintptr(unsafe.Pointer(target)), flags, 0) //nolint:gosec // kernel receives NUL-terminated child names for these pinned directory handles.
	runtime.KeepAlive(from)
	runtime.KeepAlive(destination)
	if errno != 0 {
		return &os.LinkError{Op: "exclusive rename", Old: src, New: dst, Err: errno}
	}
	return nil
}

func publicationParent(root *os.Root, path string) (*os.Root, error) {
	if !filepath.IsLocal(path) || filepath.Clean(path) != path {
		return nil, fmt.Errorf("invalid publication path %q", path)
	}
	parent, err := root.OpenRoot(".")
	if err != nil {
		return nil, err
	}
	for _, component := range strings.Split(filepath.Dir(path), "/") {
		if component == "." {
			continue
		}
		next, err := openScanDir(parent, component)
		_ = parent.Close()
		if err != nil {
			return nil, err
		}
		parent = next
	}
	return parent, nil
}

// inspectPublicationFile uses the open descriptor both for identity and fsync.
func inspectPublicationFile(root *os.Root, path string, sync func(*os.File) error) (FileIdentity, error) {
	parent, err := publicationParent(root, path)
	if err != nil {
		return FileIdentity{}, err
	}
	defer parent.Close()
	return inspectChild(parent, filepath.Base(path), sync)
}

func inspectChild(parent *os.Root, name string, sync func(*os.File) error) (FileIdentity, error) {
	file, err := parent.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return FileIdentity{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return FileIdentity{}, err
	}
	// os.Root can resolve an internal symlink even with O_NOFOLLOW. The directory
	// entry itself must be the regular file we opened, not a link to it.
	entry, err := parent.Lstat(name)
	if err != nil {
		return FileIdentity{}, err
	}
	if !info.Mode().IsRegular() || !os.SameFile(info, entry) {
		return FileIdentity{}, fmt.Errorf("not a regular publication file: %q", file.Name())
	}
	if sync != nil {
		if err := sync(file); err != nil {
			return FileIdentity{}, err
		}
	}
	return IdentifyFile(info), nil
}

func (d publicationDisk) syncParents(root *os.Root, path string) error {
	for {
		parent, err := publicationParent(root, path)
		if err != nil {
			return err
		}
		file, err := parent.Open(".")
		_ = parent.Close()
		if err != nil {
			return err
		}
		err = d.sync(file)
		_ = file.Close()
		if err != nil {
			return err
		}
		path = filepath.Dir(path)
		if path == "." {
			return nil
		}
	}
}

func (d publicationDisk) move(root *os.Root, step publicationRename) (FileIdentity, error) {
	source, err := publicationParent(root, step.From)
	if err != nil {
		return FileIdentity{}, err
	}
	defer source.Close()
	target, err := publicationParent(root, step.To)
	if err != nil {
		return FileIdentity{}, err
	}
	defer target.Close()
	sourceFD, err := source.Open(".")
	if err != nil {
		return FileIdentity{}, err
	}
	defer sourceFD.Close()
	targetFD, err := target.Open(".")
	if err != nil {
		return FileIdentity{}, err
	}
	defer targetFD.Close()
	if err := d.rename(sourceFD, filepath.Base(step.From), targetFD, filepath.Base(step.To)); err != nil {
		return FileIdentity{}, err
	}
	// This stat must be after rename: a path can change after even the last preflight check.
	name := filepath.Base(step.To)
	info, err := target.Lstat(name)
	if err != nil {
		return FileIdentity{}, err
	}
	actual := IdentifyFile(info)
	// A later rollback may have to return a racing symlink. Identify the entry
	// itself, never its target. For normal media require an fstat of the file.
	if info.Mode().IsRegular() {
		observed, err := inspectChild(target, name, nil)
		if err != nil {
			return actual, err
		}
		actual = observed
	}
	if actual != step.Identity {
		return actual, fmt.Errorf("%w: identity changed during rename of %q", ErrFailedPrecondition, step.From)
	}
	return actual, errors.Join(d.sync(sourceFD), d.sync(targetFD))
}

// undo first checks From: an unstarted install may still have the old video at To.
// Resync even a previously undone rename before declaring rollback durable.
func (d publicationDisk) undo(root *os.Root, step publicationRename) error {
	got, err := publicationEntry(root, step.From)
	switch {
	case err == nil && got == step.Identity:
		return errors.Join(d.syncParents(root, step.From), d.syncParents(root, step.To))
	case !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("rollback source %q occupied or unreadable (identity %+v): %w", step.From, got, errors.Join(ErrFailedPrecondition, err))
	}
	got, err = publicationEntry(root, step.To)
	if err != nil || got != step.Identity {
		return fmt.Errorf("cannot identify %q for rollback: %w", step.To, errors.Join(ErrFailedPrecondition, err))
	}
	_, err = d.move(root, publicationRename{step.To, step.From, step.Identity})
	return err
}

func publicationEntry(root *os.Root, path string) (FileIdentity, error) {
	parent, err := publicationParent(root, path)
	if err != nil {
		return FileIdentity{}, err
	}
	defer parent.Close()
	info, err := parent.Lstat(filepath.Base(path))
	if err != nil {
		return FileIdentity{}, err
	}
	return IdentifyFile(info), nil
}
