package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	rpc "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

// Gate one invocation of the real encoder, not the importer. A test may
// release it normally or fail it under an allocation limit without changing its input.
func gateImportEncoder(t *testing.T) (arm func(), release func(bool), attempts func() int) {
	t.Helper()
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	fifo := filepath.Join(dir, "continue")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	pipe, err := os.OpenFile(fifo, os.O_RDWR, 0o600) //nolint:gosec // Private FIFO in t.TempDir().
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pipe.Close() })
	const shim = `#!/bin/sh
set -eu
if [ -f "$GATE/armed" ]; then
  if [ -f "$GATE/first" ]; then
    rm "$GATE/first"
    echo run >> "$GATE/attempts"
    read -r fail < "$GATE/continue"
    if [ "$fail" = true ]; then exec "$ENCODER" -max_alloc 1 "$@"; fi
  else
    echo run >> "$GATE/attempts"
  fi
fi
exec "$ENCODER" "$@"
`
	if err := os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte(shim), 0o700); err != nil { //nolint:gosec // Test-only executable under t.TempDir.
		t.Fatal(err)
	}
	t.Setenv("GATE", dir)
	t.Setenv("ENCODER", bin)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	log := filepath.Join(dir, "attempts")
	writeImportFile(t, log, "")
	arm = func() {
		writeImportFile(t, filepath.Join(dir, "first"), "")
		writeImportFile(t, filepath.Join(dir, "armed"), "")
	}
	release = func(fail bool) {
		if _, err := fmt.Fprintln(pipe, fail); err != nil {
			t.Fatal(err)
		}
	}
	attempts = func() int { return strings.Count(readImportFile(t, log), "run\n") }
	return arm, release, attempts
}

func TestImportFailedPreparationRequiresRetryAfterRestart(t *testing.T) {
	arm, release, attempts := gateImportEncoder(t)
	server := newImportServer(t, "movie")
	movie, dir := server.movie(t, "Sundial", 123, "en")
	stem := filepath.Join(dir, "Sundial.2020.720p.HDTV-GRP")
	oldVideo, oldSub := stem+".mp4", stem+".en.srt"
	importFFmpeg(t, oldVideo, "-c:v", "libx264", "-c:a", "aac", "-metadata:s:a", "language=eng")
	writeImportFile(t, oldSub, "1\n00:00:00,100 --> 00:00:00,900\nOld subtitle\n\n")
	tasks := rpc.NewTaskServiceClient(server.client)
	before := waitForLibraryTask(t, server.app.done, tasks, "library.scan", time.Time{})
	runLibraryTask(t, server.app.done, tasks, "library.scan", before)
	old := server.movieFile(t, movie)
	if old.GetQuality() != "HDTV-720p" || len(old.GetSubtitleFiles()) != 1 {
		t.Fatalf("scanned old release = %v", old)
	}
	saved := map[string]string{oldVideo: readImportFile(t, oldVideo), oldSub: readImportFile(t, oldSub)}
	assertOld := func() {
		t.Helper()
		if got := server.movieFile(t, movie); !proto.Equal(old, got) {
			t.Fatalf("catalog replaced before successful retry: %v", got)
		}
		if files := importInventory(t, dir); !slices.Equal(files, []string{oldSub, oldVideo}) {
			t.Fatalf("files visible before retry: %v", files)
		}
		for path, bytes := range saved {
			if readImportFile(t, path) != bytes {
				t.Fatalf("old file changed: %s", path)
			}
		}
		server.history(t)
	}
	const name = "Sundial.2020.1080p.BluRay.DTS.x264-GRP.mkv"
	src := filepath.Join(server.downloads, name)
	importFFmpeg(t, src, "-c:v", "libx264", "-c:a", "dca", "-strict", "-2", "-metadata:s:a", "language=eng")
	source := readImportFile(t, src)
	arm()
	server.torrent(t, testHash, name, "movies", "uploading", name)
	server.enable(t)
	server.wait(t, "linked upgrade", func() bool { return server.item(t, testHash).GetLink().GetCoverage().GetMovieId() == movie })
	server.wait(t, "first normalization entering encoder", func() bool { return attempts() > 0 })
	assertOld()
	release(true)
	var issue *pb.Issue
	server.wait(t, "failed preparation issue", func() bool { issue = server.issue(t, testHash, name, "transcode_failed"); return issue != nil })
	assertOld()
	server.restartCompleted(t)
	if got := server.issues(t); len(got) != 1 || !proto.Equal(got[0], issue) || attempts() != 1 {
		t.Fatalf("after restart: attempts=%d, issues=%v; want original failure only", attempts(), got)
	}
	assertOld()
	if readImportFile(t, src) != source {
		t.Fatal("failed preparation changed the original before retry")
	}
	api := rpc.NewDownloadActivityServiceClient(server.client)
	req := &pb.RetryImportRequest{ClientId: server.clientID, ItemId: testHash, IssueId: issue.GetId()}
	if _, err := api.RetryImport(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	server.waitDeleted(t, testHash)
	if issues := server.issues(t); len(issues) != 0 {
		t.Fatalf("successful retry left import issues: %v", issues)
	}
	newFile := server.movieFile(t, movie)
	tracks := newFile.GetMediaInfo().GetTracks()
	if len(tracks) != 2 || tracks[1].GetKind() != "audio" || tracks[1].GetCodec() != "aac" || !strings.Contains(filepath.Base(newFile.GetPath()), "[AAC ") || strings.Contains(filepath.Base(newFile.GetPath()), "DTS") {
		t.Fatalf("retry name/snapshot=%v", newFile)
	}
	if files := importInventory(t, dir); !slices.Equal(files, []string{newFile.GetPath()}) {
		t.Fatalf("library after retry = %v", files)
	}
	if attempts() != 2 {
		t.Fatalf("normalizations=%d, want failure and one retry", attempts())
	}
	server.history(t, fmt.Sprintf("%s/M%d", testHash, movie))
}

func TestImportRetriesRefusedCleanupWithoutRepublishing(t *testing.T) {
	server := newImportServer(t, "movie")
	movie, dir := server.movie(t, "Sundial", 123, "en")
	const name = "Sundial.2020.1080p.BluRay-GRP.mp4"
	src := filepath.Join(server.downloads, name)
	makeImportMP4(t, src)
	source := readImportFile(t, src)
	server.torrent(t, testHash, name, "movies", "uploading", name)
	server.peer.mu.Lock()
	server.peer.refuseDeletes = true
	server.peer.mu.Unlock()
	server.enable(t)

	server.wait(t, "peer refusing imported torrent deletion", func() bool {
		server.peer.mu.Lock()
		defer server.peer.mu.Unlock()
		return server.peer.refusedDeletes > 0
	})
	server.wait(t, "credited torrent still queued after refusal", func() bool {
		return server.item(t, testHash).GetLink().GetImported()
	})
	if readImportFile(t, src) != source {
		t.Fatal("published torrent source changed before the peer accepted deletion")
	}
	published := server.movieFile(t, movie)
	credit := fmt.Sprintf("%s/M%d", testHash, movie)
	server.history(t, credit)

	// The peer now accepts deletes. Do not request another pass or restart the importer.
	server.peer.mu.Lock()
	server.peer.refuseDeletes = false
	server.peer.mu.Unlock()
	server.waitDeleted(t, testHash)
	if got := server.movieFile(t, movie); !proto.Equal(got, published) {
		t.Fatalf("cleanup retry changed the published movie: before=%v after=%v", published, got)
	}
	if got := importInventory(t, dir); !slices.Equal(got, []string{published.GetPath()}) {
		t.Fatalf("library after cleanup retry = %v", got)
	}
	server.history(t, credit)
}

func TestImportRetryClearsOnlyItsOwnIssueBeforeInterruptedPass(t *testing.T) {
	arm, release, attempts := gateImportEncoder(t)
	server := newImportServer(t, "series")
	server.show(t)
	const (
		pack      = "Signal.S01.1080p.WEB-DL-NTb"
		retried   = "Signal.S01E01.1080p.WEB-DL-NTb.mkv"
		duplicate = "Signal.S01E01.1080p.BluRay-GRP.mkv"
		later     = "Signal.S01E02.1080p.WEB-DL-NTb.mkv"
	)
	for _, name := range []string{retried, later} {
		importFFmpeg(t, filepath.Join(server.downloads, name), "-c:v", "libx264", "-c:a", "dca", "-strict", "-2", "-metadata:s:a", "language=eng")
	}
	writeImportFile(t, filepath.Join(server.downloads, duplicate), "invalid media")
	arm()
	server.torrent(t, testHash, pack, "tv", "uploading", retried, duplicate)
	server.enable(t)
	server.wait(t, "initial encoder attempt", func() bool { return attempts() == 1 })
	release(true)
	var failed, other *pb.Issue
	server.wait(t, "both E01 files failed", func() bool {
		failed = server.issue(t, testHash, retried, "transcode_failed")
		other = server.issue(t, testHash, duplicate, "transcode_failed")
		return failed != nil && other != nil
	})
	server.history(t)

	server.torrent(t, testHash, pack, "tv", "uploading", retried, duplicate, later)
	arm()
	api := rpc.NewDownloadActivityServiceClient(server.client)
	if _, err := api.RetryImport(t.Context(), &pb.RetryImportRequest{ClientId: server.clientID, ItemId: testHash, IssueId: failed.GetId()}); err != nil {
		t.Fatal(err)
	}
	server.wait(t, "retried E01 entering encoder", func() bool { return attempts() == 2 })
	arm() // Gate E02 before the retried E01 is released to publish.
	release(false)
	server.wait(t, "E02 blocked in encoder", func() bool { return attempts() == 3 })
	server.app.stop(t)

	server.history(t, testHash+"/S1E1")
	var ids []int32
	if err := server.row(`SELECT ARRAY(SELECT id FROM issues WHERE source='downloads.import' ORDER BY id)`).Scan(&ids); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids, []int32{other.GetId()}) {
		t.Fatalf("persisted issue IDs after interrupt = %v, want only the other E01 failure %d (retried issue %d was credited)", ids, other.GetId(), failed.GetId())
	}

	server.start(t)
	server.wait(t, "restart credits only the interrupted episode", func() bool { return server.item(t, testHash).GetLink().GetImported() })
	server.history(t, testHash+"/S1E1", testHash+"/S1E2")
	if attempts() != 4 {
		t.Fatalf("encoder attempts = %d, want one initial failure, one retry, and two E02 attempts", attempts())
	}
}
