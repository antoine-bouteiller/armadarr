package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	rpc "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

// All the candidates (even the symlink target and unlisted neighbor) are
// playable. Rejecting them must not depend on the decoder failing.
func TestImportReadsOnlyTheSettledManifest(t *testing.T) {
	const (
		firstOffer  = "Signal.S01E01.1080p.WEB-DL-NTb"
		failedOffer = "Signal.S01E02.1080p.WEB-DL-NTb"
		otherOffer  = "Signal.S01E03.1080p.WEB-DL-NTb"
		valid       = firstOffer + ".mp4"
		failed      = failedOffer + ".mp4"
		neighbor    = otherOffer + ".mp4"
	)
	for _, scenario := range []string{"flat shared directory", "single file content path", "save path changes during listing"} {
		t.Run(scenario, func(t *testing.T) {
			server := newImportServer(t, "series")
			server.show(t)
			src := filepath.Join(server.downloads, valid)
			makeImportMP4(t, src)
			files := []string{valid}
			excluded := map[string]string{}
			var moved, outside string
			switch scenario {
			case "flat shared directory":
				other := filepath.Join(server.downloads, neighbor)
				outside = filepath.Join(t.TempDir(), "Signal.S01E02.mp4")
				for _, path := range []string{other, outside} {
					makeImportMP4(t, path)
					excluded[path] = readImportFile(t, path)
				}
				if err := os.Symlink(outside, filepath.Join(server.downloads, failed)); err != nil {
					t.Fatal(err)
				}
				files = append(files, failed)
				server.torrent(t, "cc000000000000000000000000000000000000cc", "Neighbor", "unmanaged", "uploading", neighbor)
				server.offerReleases(t, false, firstOffer, failedOffer, otherOffer)
			case "save path changes during listing":
				moved = filepath.Join(server.downloads, "moved")
				if err := os.Mkdir(moved, 0o700); err != nil {
					t.Fatal(err)
				}
				writeImportFile(t, filepath.Join(moved, valid), readImportFile(t, src))
			}
			server.torrent(t, testHash, "Signal.S01E01-E03.1080p.WEB-DL-NTb", "tv", "uploading", files...)
			if moved != "" {
				server.peer.mu.Lock()
				item := server.peer.torrents[testHash]
				item.MoveTo = moved
				server.peer.torrents[testHash] = item
				server.peer.mu.Unlock()
			}
			server.enable(t)
			if moved != "" {
				// A second listing demonstrates a completed deferred pass, not a pre-import snapshot.
				server.wait(t, "retry after the move between info reads", func() bool { return server.peer.manifests.Load() >= 2 })
				if got := importInventory(t, filepath.Join(server.root, "Signal")); len(got) != 0 {
					t.Fatalf("unstable manifest published %v", got)
				}
				server.history(t)
				link := server.item(t, testHash).GetLink()
				if link.GetImported() || !slices.Equal(link.GetCoverage().GetSeries().GetEpisodeIds(), []int32{1, 2, 3}) {
					t.Fatalf("unstable inspection changed prediction: %v", link)
				}
				server.peer.mu.Lock()
				item := server.peer.torrents[testHash]
				item.MoveTo = ""
				server.peer.torrents[testHash] = item
				server.peer.mu.Unlock()
			}
			var failure *pb.Issue
			if outside != "" {
				server.wait(t, "manifest capture failure", func() bool {
					failure = server.issue(t, testHash, failed, "import_file_failed")
					return failure != nil
				})
				server.replayPolls(t)
			} else {
				server.wait(t, "stable valid video imported", func() bool { return server.item(t, testHash).GetLink().GetImported() })
			}
			checkE01Only := func() {
				t.Helper()
				server.history(t, testHash+"/S1E1")
				paths := importInventory(t, filepath.Join(server.root, "Signal"))
				if len(paths) != 1 || readImportFile(t, paths[0]) != readImportFile(t, src) {
					t.Fatalf("title files=%v, want only the regular E01 manifest video", paths)
				}
				series, err := rpc.NewLibraryServiceClient(server.client).GetSeries(t.Context(), &pb.GetSeriesRequest{Id: 1})
				if err != nil {
					t.Fatal(err)
				}
				show := series.GetSeries()
				if len(show.GetFiles()) != 1 || show.GetFiles()[0].GetPath() != paths[0] || len(show.GetSeasons()) != 1 || len(show.GetSeasons()[0].GetEpisodes()) != 6 {
					t.Fatalf("catalog = %v, want only E01's file", show)
				}
				for _, episode := range show.GetSeasons()[0].GetEpisodes() {
					var wantFileID int32
					if episode.GetNumber() == 1 {
						wantFileID = show.GetFiles()[0].GetId()
					}
					if episode.GetFileId() != wantFileID {
						t.Fatalf("episode %d has file %d, want %d", episode.GetNumber(), episode.GetFileId(), wantFileID)
					}
				}
				for path, before := range excluded {
					if readImportFile(t, path) != before {
						t.Fatalf("changed excluded source %s", path)
					}
				}
			}
			checkE01Only()
			if outside == "" {
				if issues := server.issues(t); len(issues) != 0 {
					t.Fatalf("unexpected issues for settled torrent: %v", issues)
				}
				return
			}

			checkPending := func() {
				t.Helper()
				item := server.item(t, testHash)
				link := item.GetLink()
				coverage := link.GetCoverage().GetSeries()
				if item.GetStatus() != pb.DownloadStatus_DOWNLOAD_STATUS_COMPLETED || link.GetImported() ||
					coverage.GetSeriesId() != 1 || !slices.Equal(coverage.GetEpisodeIds(), []int32{1, 2}) {
					t.Fatalf("queue item = %v; want completed but not fully imported with E01 and E02 coverage", item)
				}
				if issues := server.issues(t); len(issues) != 1 || issues[0].GetId() != failure.GetId() ||
					issues[0].GetSubject() != failed || issues[0].GetReason() != "import_file_failed" {
					t.Fatalf("issues = %v; want only the original E02 import failure", issues)
				}
				server.episodeHeld(t, 1, firstOffer, false)
				server.episodeHeld(t, 2, failedOffer, true)
				server.episodeHeld(t, 3, otherOffer, false)
			}
			checkPending()
			failedPath := filepath.Join(server.downloads, failed)
			if target, err := os.Readlink(failedPath); err != nil || target != outside {
				t.Fatalf("failed source link = %q, %v; want unchanged link to %q", target, err, outside)
			}
			if err := os.Remove(failedPath); err != nil {
				t.Fatal(err)
			}
			writeImportFile(t, failedPath, excluded[outside])
			// Reinspection can now capture E02, but must keep its hold and not publish before an explicit retry.
			server.restartCompleted(t)
			checkE01Only()
			checkPending()

			if _, err := rpc.NewDownloadActivityServiceClient(server.client).RetryImport(t.Context(), &pb.RetryImportRequest{
				ClientId: server.clientID, ItemId: testHash, IssueId: failure.GetId(),
			}); err != nil {
				t.Fatal(err)
			}
			server.wait(t, "E02 credited and issue cleared after retry", func() bool {
				return server.item(t, testHash).GetLink().GetImported() && len(server.issues(t)) == 0
			})
			server.history(t, testHash+"/S1E1", testHash+"/S1E2")
			server.episodeHeld(t, 2, failedOffer, false)
		})
	}
}

func makeImportMP4(t *testing.T, path string) {
	t.Helper()
	importFFmpeg(t, path, "-c:v", "libx264", "-c:a", "aac", "-metadata:s:a", "language=eng", "-metadata", "title="+filepath.Base(path))
}
