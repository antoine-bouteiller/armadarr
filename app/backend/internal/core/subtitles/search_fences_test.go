package subtitles

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

func TestSearchCannotInstallCandidateBlockedWhileChecking(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	other := suite.movie(t, 601)
	vetting := suite.sidecar(t, other, "en", "inconclusive", text)
	suite.providerRow(t, vetting)
	vad, plain, _ := suite.timedVideo(t, file)
	stub := suite.configure(t, "123")
	stub.bodies["123"] = plain
	var reviewErr error
	vad.hook = func() error {
		reviewErr = suite.Review(t.Context(), vetting.ID, *vetting.Generation, false)
		return reviewErr
	}

	rows, err := suite.Search(t.Context(), file.ID)
	if reviewErr != nil || !slices.Equal(stub.downloads, []string{"123"}) || vad.calls != 1 {
		t.Fatalf("fixture did not block during check: review %v, downloads %v, detector calls %d", reviewErr, stub.downloads, vad.calls)
	}
	assertNoSearchSidecar(t, file)
	if len(rows) != 0 || !errors.Is(err, library.ErrFailedPrecondition) {
		t.Fatalf("blocked candidate: installed %d, error %v", len(rows), err)
	}
	suite.count(t, "subtitle_files WHERE origin='provider' AND verdict='invalid'", 1)
	suite.count(t, "subtitle_files", 1)
	suite.count(t, "subtitle_blocklist WHERE provider='opensubtitlescom' AND provider_subtitle_id='123'", 1)
	suite.count(t, "history WHERE event='subtitle_blocklisted'", 1)
	suite.count(t, "history WHERE event='subtitle_downloaded'", 0)
	suite.count(t, "issues WHERE reason='missing_subtitle'", 2)
}

func TestSearchCannotReplaceInvalidDestinationOnDifferentDevice(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	_, plain, _ := suite.timedVideo(t, file)
	old := suite.sidecar(t, file, "en", "invalid", text)
	stub := suite.configure(t, "replacement")
	stub.bodies["replacement"] = plain

	// Simulate a remount by changing only the stored device, leaving inode, size and mtime intact.
	suite.exec(t, `UPDATE subtitle_files SET device=device # 1 WHERE id=$1`, old.ID)
	rows, err := suite.Search(t.Context(), file.ID)
	if body, err := os.ReadFile(old.Path); err != nil || string(body) != text {
		t.Fatalf("device mismatch must preserve the old bytes: read error %v", err)
	}
	if len(rows) != 0 || !errors.Is(err, library.ErrFailedPrecondition) || !slices.Equal(stub.downloads, []string{"replacement"}) {
		t.Fatalf("device mismatch: installed %d, error %v, downloads %v", len(rows), err, stub.downloads)
	}
	var device, inode int64
	if err := suite.pool.QueryRow(t.Context(), `SELECT device,inode FROM subtitle_files WHERE id=$1 AND verdict='invalid' AND origin='external'`, old.ID).Scan(&device, &inode); err != nil || device != catalogBits(old.Generation.Device)^1 || inode != catalogBits(old.Generation.Inode) {
		t.Fatalf("invalid destination changed: device %d, inode %d, error %v", device, inode, err)
	}
	suite.count(t, "history", 0)
	suite.count(t, "file_publications", 0)
	suite.count(t, "issues WHERE reason='missing_subtitle'", 1)

	// The same replacement is permitted when the invalid row's device matches.
	suite.exec(t, `UPDATE subtitle_files SET device=device # 1 WHERE id=$1`, old.ID)
	rows, err = suite.Search(t.Context(), file.ID)
	if err != nil || len(rows) != 1 || rows[0].ID != old.ID || rows[0].Verdict != "passed" {
		t.Fatalf("matching device: installed %d, error %v", len(rows), err)
	}
	if body, err := os.ReadFile(old.Path); err != nil || string(body) != plain {
		t.Fatalf("matching invalid destination should be replaced, read error %v", err)
	}
	suite.count(t, "history WHERE event='subtitle_downloaded'", 1)
	suite.count(t, "issues", 0)
}

func TestSearchDiscardsBothVerdictsForReplacedVideo(t *testing.T) {
	for _, verdict := range []string{"passed", "invalid"} {
		t.Run(verdict, func(t *testing.T) {
			suite := newFixture(t)
			file := suite.movie(t, 600)
			vad, plain, _ := suite.timedVideo(t, file)
			stub := suite.configure(t, "candidate")
			stub.bodies["candidate"] = plain
			if verdict == "invalid" {
				stub.bodies["candidate"] = truncatedTrack(t, plain)
			}
			stat, err := os.Stat(file.Path)
			if err != nil {
				t.Fatal(err)
			}
			body, err := os.ReadFile(file.Path)
			if err != nil {
				t.Fatal(err)
			}
			vad.hook = func() error {
				// The pinned descriptor was already sampled. Replace the same bytes under its path.
				replace(t, file.Path, string(body), stat.ModTime().UnixNano())
				return nil
			}

			rows, err := suite.Search(t.Context(), file.ID)
			if len(rows) != 0 || !errors.Is(err, library.ErrFailedPrecondition) || vad.calls != 1 || !slices.Equal(stub.downloads, []string{"candidate"}) {
				t.Fatalf("stale verdict %s: installed %d, error %v, detector calls %d, downloads %v", verdict, len(rows), err, vad.calls, stub.downloads)
			}
			assertNoSearchSidecar(t, file)
			suite.count(t, "subtitle_blocklist", 0)
			suite.count(t, "subtitle_files", 0)
			suite.count(t, "history", 0)
			suite.count(t, "file_publications", 0)
			suite.count(t, "issues WHERE reason='missing_subtitle'", 1)
		})
	}
}

func assertNoSearchSidecar(t *testing.T, file library.MediaFile) {
	t.Helper()
	path := filepath.Join(filepath.Dir(file.Path), "Film.en.srt")
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no installed sidecar at %s, stat error %v", path, err)
	}
}
