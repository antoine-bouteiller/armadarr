package importing

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

// sourceFile is the closed description of a regular manifest file.
type sourceFile struct {
	Name     string
	Identity library.FileIdentity
	savePath string
}

var errNotRegularSource = errors.New("not a regular file")

func openDownloadSavePath(downloadRoot, savePath string) (*os.File, error) {
	downloadRoot, savePath = trimDirectorySlash(downloadRoot), trimDirectorySlash(savePath)
	if !filepath.IsAbs(downloadRoot) || filepath.Clean(downloadRoot) != downloadRoot ||
		!filepath.IsAbs(savePath) || filepath.Clean(savePath) != savePath {
		return nil, fmt.Errorf("download root and save path must be canonical absolute paths")
	}
	relative, err := filepath.Rel(downloadRoot, savePath)
	if err != nil || !filepath.IsLocal(relative) {
		return nil, fmt.Errorf("save path %q is outside download root %q", savePath, downloadRoot)
	}
	return openSourceDirectory(savePath)
}

func trimDirectorySlash(path string) string {
	trimmed := strings.TrimRight(path, "/")
	if trimmed == "" && path != "" {
		return "/"
	}
	return trimmed
}

func validSourceName(name string) bool {
	return name != "." && filepath.IsLocal(name) && filepath.Clean(name) == name && !strings.ContainsRune(name, 0)
}

func openSourceDirectory(path string) (*os.File, error) {
	root, err := os.Open("/")
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return walkSourceDirectory(root, strings.TrimPrefix(path, "/"))
}

// os.Root follows internal symlinks, including when handed O_NOFOLLOW. Walk pinned
// directory descriptors so that every individual component can refuse symlinks.
func walkSourceDirectory(root *os.File, relative string) (*os.File, error) {
	dir := root
	for child := range strings.SplitSeq(relative, "/") {
		if child == "" {
			continue
		}
		next, err := openSourceChild(dir, child, syscall.O_DIRECTORY)
		if dir != root {
			_ = dir.Close()
		}
		if err != nil {
			return nil, err
		}
		dir = next
	}
	if dir == root {
		return openSourceChild(root, ".", syscall.O_DIRECTORY)
	}
	return dir, nil
}

func openSourceChild(dir *os.File, name string, flags int) (*os.File, error) {
	path := filepath.Join(dir.Name(), name)
	for {
		fileDescriptor, err := importOpenat(int(dir.Fd()), name, flags|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK)
		runtime.KeepAlive(dir)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil {
			return nil, &os.PathError{Op: "openat", Path: path, Err: err}
		}
		return os.NewFile(uintptr(fileDescriptor), path), nil
	}
}

func openSourceFile(save *os.File, name string) (parent, file *os.File, identity library.FileIdentity, err error) {
	if !validSourceName(name) {
		return nil, nil, identity, fmt.Errorf("invalid manifest path %q", name)
	}
	dir, err := walkSourceDirectory(save, filepath.Dir(name))
	if err != nil {
		return nil, nil, identity, err
	}
	opened, err := openSourceChild(dir, filepath.Base(name), os.O_RDONLY)
	if err == nil {
		identity, err = openFileIdentity(opened)
		if err == nil {
			return dir, opened, identity, nil
		}
		_ = opened.Close()
	}
	_ = dir.Close()
	return nil, nil, identity, err
}

func openFileIdentity(file *os.File) (library.FileIdentity, error) {
	info, err := file.Stat()
	if err != nil {
		return library.FileIdentity{}, err
	}
	if !info.Mode().IsRegular() {
		return library.FileIdentity{}, fmt.Errorf("%w: %q", errNotRegularSource, file.Name())
	}
	return library.IdentifyFile(info), nil
}

func captureSource(save *os.File, name string, size int64) (sourceFile, error) {
	parent, file, identity, err := openSourceFile(save, name)
	if err != nil {
		return sourceFile{}, err
	}
	defer parent.Close()
	defer file.Close()
	if identity.SizeBytes != size {
		return sourceFile{}, fmt.Errorf("manifest size for %q: have %d bytes, want %d", name, identity.SizeBytes, size)
	}
	return sourceFile{Name: name, Identity: identity, savePath: save.Name()}, nil
}

func (s sourceFile) openExpected() (parent, file *os.File, err error) {
	save, err := openSourceDirectory(s.savePath)
	if err != nil {
		return nil, nil, err
	}
	defer save.Close()
	parent, file, identity, err := openSourceFile(save, s.Name)
	if err != nil {
		return nil, nil, err
	}
	if identity != s.Identity {
		_ = file.Close()
		_ = parent.Close()
		return nil, nil, fmt.Errorf("source changed since inspection: %q", s.Name)
	}
	return parent, file, nil
}

// Open returns a checked source descriptor; the caller must close it.
func (s sourceFile) Open() (*os.File, error) {
	parent, file, err := s.openExpected()
	if err == nil {
		_ = parent.Close()
	}
	return file, err
}

func (s sourceFile) Validate() error {
	file, err := s.Open()
	if err != nil {
		return err
	}
	return file.Close()
}

// stageHardlinkOrCopy creates a closed stage in the operation's directory, without
// replacing an existing name. The publication journal owns fsync and installation.
func stageHardlinkOrCopy(ctx context.Context, source sourceFile, mode string, root *os.Root, name string) error {
	if !validSourceName(name) || filepath.Base(name) != name {
		return fmt.Errorf("invalid staging name %q", name)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	parent, file, err := source.openExpected()
	if err != nil {
		return err
	}
	defer parent.Close()
	defer file.Close()
	switch mode {
	case library.ImportModeHardlink:
		return stageHardlink(parent, filepath.Base(source.Name), source.Identity, root, name)
	case library.ImportModeCopy:
		return stageCopy(ctx, file, source.Identity, root, name)
	default:
		return fmt.Errorf("unknown import mode %q", mode)
	}
}

func stageHardlink(parent *os.File, base string, expected library.FileIdentity, root *os.Root, name string) error {
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	for {
		err = importLinkat(int(parent.Fd()), base, int(dir.Fd()), name)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		return &os.LinkError{Op: "linkat", Old: filepath.Join(parent.Name(), base), New: name, Err: err}
	}
	// linkat does not follow a replacement symlink. Reject it or any other inode
	// linked during a race with source pathname replacement, before using the stage.
	info, err := root.Lstat(name)
	if err == nil && info.Mode().IsRegular() && library.IdentifyFile(info) == expected {
		return nil
	}
	if err == nil {
		err = fmt.Errorf("source changed during hardlink: %q", base)
	}
	return errors.Join(err, root.Remove(name))
}

func stageCopy(ctx context.Context, file *os.File, expected library.FileIdentity, root *os.Root, name string) error {
	dst, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	count, err := io.Copy(dst, io.LimitReader(stagingReader{ctx, file}, expected.SizeBytes))
	err = errors.Join(err, dst.Close())
	if err == nil {
		var current library.FileIdentity
		current, err = openFileIdentity(file)
		if err == nil && (count != expected.SizeBytes || current != expected) {
			err = fmt.Errorf("source changed during copy: %q", file.Name())
		}
	}
	if err != nil {
		return errors.Join(err, root.Remove(name))
	}
	return nil
}

type stagingReader struct {
	ctx  context.Context
	file *os.File
}

func (r stagingReader) Read(buf []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.file.Read(buf)
}
