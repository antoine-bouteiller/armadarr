package importing

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestStageHardlinkAndCopy(t *testing.T) {
	for _, mode := range []string{"hardlink", "copy"} {
		t.Run(mode, func(t *testing.T) {
			source, original := stageSource(t)
			before, err := os.Stat(original)
			if err != nil {
				t.Fatal(err)
			}
			stage := openStage(t, canonicalTempDir(t))
			if err := stageHardlinkOrCopy(t.Context(), source, mode, stage, "stage.mp4"); err != nil {
				t.Fatal(err)
			}
			after, err := stage.Stat("stage.mp4")
			if err != nil {
				t.Fatal(err)
			}
			if same := os.SameFile(before, after); same != (mode == "hardlink") {
				t.Errorf("stage shares source inode = %t in %s mode", same, mode)
			}
			assertSourceBytes(t, original, "seeding bytes")
			if err := os.Remove(original); err != nil {
				t.Fatal(err)
			}
			got, err := stage.ReadFile("stage.mp4")
			if err != nil || string(got) != "seeding bytes" {
				t.Fatalf("stage after unlinking original = %q, %v", got, err)
			}
		})
	}
}

func TestStageUsesPinnedOperationRoot(t *testing.T) {
	for _, mode := range []string{"hardlink", "copy"} {
		t.Run(mode, func(t *testing.T) {
			source, _ := stageSource(t)
			base := canonicalTempDir(t)
			name, moved := filepath.Join(base, "work"), filepath.Join(base, "moved")
			if err := os.Mkdir(name, 0o700); err != nil {
				t.Fatal(err)
			}
			stage := openStage(t, name)
			if err := os.Rename(name, moved); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(name, 0o700); err != nil {
				t.Fatal(err)
			}
			for _, bad := range []string{filepath.Join(base, "escape.mp4"), "../escape.mp4"} {
				if err := stageHardlinkOrCopy(t.Context(), source, mode, stage, bad); err == nil {
					t.Errorf("accepted stage destination %q", bad)
				}
			}
			if err := stageHardlinkOrCopy(t.Context(), source, mode, stage, "stage.mp4"); err != nil {
				t.Fatal(err)
			}
			assertSourceBytes(t, filepath.Join(moved, "stage.mp4"), "seeding bytes")
			if _, err := os.Stat(filepath.Join(name, "stage.mp4")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("replacement operation directory was written: %v", err)
			}
			if _, err := os.Stat(filepath.Join(base, "escape.mp4")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("outside destination was written: %v", err)
			}
		})
	}
}

func TestStagePreservesExistingDestination(t *testing.T) {
	for _, mode := range []string{"hardlink", "copy"} {
		t.Run(mode, func(t *testing.T) {
			source, _ := stageSource(t)
			dir := canonicalTempDir(t)
			path := filepath.Join(dir, "stage.mp4")
			writeImportFixture(t, path, "other bytes")
			if err := stageHardlinkOrCopy(t.Context(), source, mode, openStage(t, dir), "stage.mp4"); !errors.Is(err, fs.ErrExist) {
				t.Fatalf("stage collision = %v, want already exists", err)
			}
			assertSourceBytes(t, path, "other bytes")
		})
	}
}

func TestStageRefusesChangedSource(t *testing.T) {
	for _, mutation := range []string{"inode", "mtime", "size", "symlink to same inode"} {
		t.Run(mutation, func(t *testing.T) {
			source, original := stageSource(t)
			old, err := os.Stat(original)
			if err != nil {
				t.Fatal(err)
			}
			switch mutation {
			case "inode", "symlink to same inode":
				moved := original + ".old"
				if err := os.Rename(original, moved); err != nil {
					t.Fatal(err)
				}
				if mutation == "inode" {
					writeImportFixture(t, original, "changed bytes")
					if err := os.Chtimes(original, old.ModTime(), old.ModTime()); err != nil {
						t.Fatal(err)
					}
				} else if err := os.Symlink(filepath.Base(moved), original); err != nil {
					t.Fatal(err)
				}
			case "mtime":
				changed := old.ModTime().Add(time.Second)
				if err := os.Chtimes(original, changed, changed); err != nil {
					t.Fatal(err)
				}
			case "size":
				if err := os.Truncate(original, old.Size()+1); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(original, old.ModTime(), old.ModTime()); err != nil {
					t.Fatal(err)
				}
			}
			if err := source.Validate(); err == nil {
				t.Error("changed source still validates")
			}
			stage := openStage(t, canonicalTempDir(t))
			for _, mode := range []string{"hardlink", "copy"} {
				if err := stageHardlinkOrCopy(t.Context(), source, mode, stage, mode+".mp4"); err == nil {
					t.Errorf("staged changed source using %s", mode)
				}
				if _, err := stage.Lstat(mode + ".mp4"); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("%s left a stage from changed source: %v", mode, err)
				}
			}
		})
	}
}

func TestHardlinkAcrossDevicesDoesNotCopy(t *testing.T) {
	source, original := stageSource(t)
	base := os.Getenv("ARMADARR_TEST_OTHER_MOUNT")
	if base == "" {
		base = "/dev/shm"
	}
	work, err := os.MkdirTemp(base, "armadarr-import-") //nolint:usetesting // A normal TempDir would be on the source device.
	if err != nil {
		if os.Getenv("ARMADARR_TEST_OTHER_MOUNT") != "" {
			t.Fatal(err)
		}
		t.Skipf("no writable second filesystem at %s: %v", base, err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(work) }) //nolint:gosec // MkdirTemp created this directory on the second device.
	var srcStat, workStat syscall.Stat_t
	if err := syscall.Stat(original, &srcStat); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Stat(work, &workStat); err != nil {
		t.Fatal(err)
	}
	if srcStat.Dev == workStat.Dev {
		if os.Getenv("ARMADARR_TEST_OTHER_MOUNT") != "" {
			t.Fatal("configured second filesystem is on the source device")
		}
		t.Skip("source and stage reside on the same device")
	}
	stage := openStage(t, work)
	if err := stageHardlinkOrCopy(t.Context(), source, "hardlink", stage, "stage.mp4"); !errors.Is(err, syscall.EXDEV) {
		t.Fatalf("hardlink across devices = %v, want EXDEV", err)
	}
	if _, err := stage.Lstat("stage.mp4"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("hardlink failure left a stage: %v", err)
	}
	if err := stageHardlinkOrCopy(t.Context(), source, "copy", stage, "stage.mp4"); err != nil {
		t.Fatal(err)
	}
	assertSourceBytes(t, filepath.Join(work, "stage.mp4"), "seeding bytes")
}

func stageSource(t *testing.T) (sourceFile, string) {
	t.Helper()
	dir := canonicalTempDir(t)
	name := "Show.S01E04.mp4"
	path := filepath.Join(dir, name)
	writeImportFixture(t, path, "seeding bytes")
	// Whole-second precision keeps the same-size/same-mtime inode test independent of Chtimes rounding.
	modified := time.Unix(1_700_000_000, 0)
	if err := os.Chtimes(path, modified, modified); err != nil {
		t.Fatal(err)
	}
	save, err := openDownloadSavePath(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer save.Close()
	file, err := captureSource(save, name, 13)
	if err != nil {
		t.Fatal(err)
	}
	return file, path
}

func canonicalTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func openStage(t *testing.T, dir string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}

func writeImportFixture(t *testing.T, name, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertSourceBytes(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path) //nolint:gosec // Test helper reads paths the test created.
	if err != nil || string(got) != want {
		t.Fatalf("read %q = %q, %v; want %q", path, got, err, want)
	}
}

func TestSourceReopensAfterInspectionHandlesClose(t *testing.T) {
	source, _ := stageSource(t)
	file, err := source.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil || string(data) != "seeding bytes" {
		t.Fatalf("reopened source = %q, %v", data, err)
	}
}
