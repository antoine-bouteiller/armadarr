package main

import (
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	rpc "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

func TestImportPartialPack(t *testing.T) {
	server := newImportServer(t, "series")
	server.show(t)
	const name = "Signal.S01E01-E03.1080p.WEB-DL.x264-NTb"
	files := []string{"Signal.S01E01.1080p.WEB-DL-NTb.mp4", "Signal.S01E02.1080p.WEB-DL-NTb.mp4", "Signal.S01E04.1080p.WEB-DL-NTb.mp4", "Signal.S01E05E06.1080p.WEB-DL-NTb.mp4", "Signal.S01E03.sample.mp4"}
	for _, file := range files {
		importFFmpeg(t, filepath.Join(server.downloads, file), "-c:v", "libx264", "-c:a", "aac", "-metadata:s:a", "language=eng", "-metadata", "title="+file)
	}
	server.torrent(t, testHash, name, "tv", "downloading", files...)
	server.enable(t)
	server.wait(t, "predicted E01-E03", func() bool {
		return slices.Equal(server.item(t, testHash).GetLink().GetCoverage().GetSeries().GetEpisodeIds(), []int32{1, 2, 3})
	})
	server.torrent(t, testHash, name, "tv", "uploading", files...)
	server.wait(t, "completed seeding pack", func() bool {
		return server.item(t, testHash).GetStatus() == pb.DownloadStatus_DOWNLOAD_STATUS_COMPLETED
	})
	imported := func() bool {
		it := server.item(t, testHash)
		link := it.GetLink()
		return it.GetStatus() == pb.DownloadStatus_DOWNLOAD_STATUS_COMPLETED && link.GetImported() && link.GetCoverage().GetSeries().GetSeriesId() == 1 && slices.Equal(link.GetCoverage().GetSeries().GetEpisodeIds(), []int32{1, 2, 4})
	}
	server.wait(t, "published E01/E02/E04 and effective imported coverage", imported)
	server.wait(t, "multi-episode issue", func() bool { return server.issue(t, testHash, files[3], "multi_episode_file") != nil })
	issue := server.issue(t, testHash, files[3], "multi_episode_file")
	_, err := rpc.NewDownloadActivityServiceClient(server.client).AssignImportFile(t.Context(), &pb.AssignImportFileRequest{ClientId: server.clientID, ItemId: testHash, IssueId: issue.GetId(), File: files[3], Target: &pb.AssignImportFileRequest_EpisodeId{EpisodeId: 5}})
	wantImportPrecondition(t, err)
	check := func() {
		t.Helper()
		server.history(t, testHash+"/S1E1", testHash+"/S1E2", testHash+"/S1E4")
		if issues := server.issues(t); len(issues) != 1 || issues[0].GetId() != issue.GetId() || issues[0].GetReason() != "multi_episode_file" || !imported() {
			t.Fatalf("wrong effective coverage or issues after replay: %v; %v", server.item(t, testHash), issues)
		}
		series, err := rpc.NewLibraryServiceClient(server.client).GetSeries(t.Context(), &pb.GetSeriesRequest{Id: 1})
		if err != nil {
			t.Fatal(err)
		}
		show := series.GetSeries()
		if len(show.GetFiles()) != 3 || len(show.GetSeasons()) != 1 || len(show.GetSeasons()[0].GetEpisodes()) != 6 {
			t.Fatalf("wrong partial pack catalog: %v", show)
		}
		var paths []string
		byID := map[int32]string{}
		for _, file := range show.GetFiles() {
			byID[file.GetId()] = file.GetPath()
			paths = append(paths, file.GetPath())
		}
		slices.Sort(paths)
		if got := importInventory(t, filepath.Join(server.root, "Signal")); !slices.Equal(got, paths) {
			t.Fatalf("published paths=%v, catalog paths=%v", got, paths)
		}
		for _, episode := range show.GetSeasons()[0].GetEpisodes() {
			number := episode.GetNumber()
			source := map[int32]string{1: files[0], 2: files[1], 4: files[2]}[number]
			if source == "" {
				if episode.GetFileId() != 0 {
					t.Fatalf("E%02d got file %d", number, episode.GetFileId())
				}
				continue
			}
			if readImportFile(t, byID[episode.GetFileId()]) != readImportFile(t, filepath.Join(server.downloads, source)) {
				t.Fatalf("E%02d has the wrong media", number)
			}
		}
	}
	server.replayPolls(t)
	check()
	server.restartCompleted(t)
	check()
	server.peer.mu.Lock()
	deleted := slices.Clone(server.peer.deleted)
	server.peer.mu.Unlock()
	if len(deleted) != 0 {
		t.Fatalf("pack with a multi-episode issue was deleted: %v", deleted)
	}
	var offers []string
	for number := 1; number <= 6; number++ {
		offers = append(offers, fmt.Sprintf("Signal.S01E%02d.1080p.WEB-DL-NTb", number))
	}
	server.checkRSSWinners(t, offers, []string{"/3.torrent", "/5.torrent", "/6.torrent"})
}

func TestImportPackPredictionGrowthPreservesImport(t *testing.T) {
	arm, release, attempts := gateImportEncoder(t)
	server := newImportServer(t, "series")
	server.show(t)
	const name = "Signal.S01.1080p.WEB-DL.x264-NTb"
	const file = "Signal.S01E01.1080p.WEB-DL.x264-NTb.mkv"
	const duplicate = "Signal.S01E01.1080p.BluRay-GRP.mkv"
	src := filepath.Join(server.downloads, file)
	importFFmpeg(t, src, "-c:v", "libx264", "-c:a", "dca", "-strict", "-2", "-metadata:s:a", "language=eng")
	// A failed second copy of E01 keeps the credited pack live without expanding its effective coverage.
	duplicatePath := filepath.Join(server.downloads, duplicate)
	if err := os.Symlink(src, duplicatePath); err != nil {
		t.Fatal(err)
	}
	arm()
	server.torrent(t, testHash, name, "tv", "uploading", file, duplicate)
	server.enable(t)
	server.wait(t, "normalization entering encoder", func() bool { return attempts() > 0 })
	release(false)
	var failure *pb.Issue
	server.wait(t, "credited pack with a failed duplicate", func() bool {
		failure = server.issue(t, testHash, duplicate, "import_file_failed")
		return failure != nil && server.item(t, testHash).GetLink().GetImported()
	})
	server.replayPolls(t)

	linkState := func() (time.Time, []int32, []int32) {
		t.Helper()
		var generation time.Time
		var prediction, inspected []int32
		if err := server.row(`SELECT linked_at, episode_ids, inspected_episode_ids FROM activity_links WHERE client_id=$1 AND item_id=$2 AND origin='automatic'`, server.clientID, testHash).Scan(&generation, &prediction, &inspected); err != nil {
			t.Fatal(err)
		}
		return generation, prediction, inspected
	}
	session := func() string {
		t.Helper()
		queue, err := rpc.NewDownloadQueueServiceClient(server.client).GetQueue(t.Context(), &pb.GetQueueRequest{})
		if err != nil {
			t.Fatal(err)
		}
		queues := queue.GetQueues()
		if len(queues) != 1 || queues[0].GetClientId() != server.clientID || queues[0].GetState().GetSessionId() == "" {
			t.Fatalf("missing observed session: %v", queues)
		}
		return queues[0].GetState().GetSessionId()
	}
	catalogFiles := func() []int32 {
		t.Helper()
		var episodes []int32
		var files int
		if err := server.row(`SELECT ARRAY(SELECT coalesce(media_file_id,0) FROM episodes WHERE series_id=1 ORDER BY episode_number), (SELECT count(*) FROM media_files)`).Scan(&episodes, &files); err != nil {
			t.Fatal(err)
		}
		if files != 1 || len(episodes) == 0 || episodes[0] == 0 {
			t.Fatalf("catalog files=%d, episode file IDs=%v; want one file attached to E01", files, episodes)
		}
		return episodes
	}
	generation, prediction, inspected := linkState()
	if !slices.Equal(prediction, []int32{1, 2, 3, 4, 5, 6}) || !slices.Equal(inspected, []int32{1}) {
		t.Fatalf("expected S01 prediction and inspected E01, got %v and %v", prediction, inspected)
	}
	originalSession, manifests := session(), server.peer.manifests.Load()
	fileID := catalogFiles()[0]

	server.exec(`INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview,aired_at) VALUES (1,1,7,107,'Part 7','','2020-01-01')`)
	expanded := []int32{1, 2, 3, 4, 5, 6, 7}
	server.wait(t, "poll with E07 in the stored prediction", func() bool {
		_, prediction, _ := linkState()
		return slices.Equal(prediction, expanded)
	})
	server.replayPolls(t)
	check := func() {
		t.Helper()
		current, prediction, inspected := linkState()
		if !current.Equal(generation) || !slices.Equal(prediction, expanded) || !slices.Equal(inspected, []int32{1}) {
			t.Errorf("prediction growth changed attribution: generation=%v (was %v), prediction=%v, inspection=%v", current, generation, prediction, inspected)
		}
		link := server.item(t, testHash).GetLink()
		if !link.GetImported() || !slices.Equal(link.GetCoverage().GetSeries().GetEpisodeIds(), []int32{1}) {
			t.Errorf("wrong imported/effective queue coverage: %v", link)
		}
		if tries, issues := attempts(), server.issues(t); tries != 1 || len(issues) != 1 || issues[0].GetId() != failure.GetId() {
			t.Errorf("replayed import: normalization attempts=%d, issues=%v", tries, issues)
		}
		if got := catalogFiles(); !slices.Equal(got, []int32{fileID, 0, 0, 0, 0, 0, 0}) {
			t.Errorf("episode file IDs=%v; only E01 should retain the original file %d", got, fileID)
		}
		server.history(t, testHash+"/S1E1")
	}
	check()
	if got := session(); got != originalSession || server.peer.manifests.Load() != manifests {
		t.Errorf("same-session poll unexpectedly restarted inspection: session=%s (was %s), manifests=%d (was %d)", got, originalSession, server.peer.manifests.Load(), manifests)
	}
	server.restartCompleted(t)
	if session() == originalSession {
		t.Fatal("expected a fresh session on restart")
	}
	check()
	server.checkRSSWinners(t, []string{"Signal.S01E01.1080p.WEB-DL-NTb", "Signal.S01E07.1080p.WEB-DL-NTb"}, []string{"/2.torrent"})

	if err := os.Remove(duplicatePath); err != nil {
		t.Fatal(err)
	}
	writeImportFile(t, duplicatePath, readImportFile(t, src))
	if _, err := rpc.NewDownloadActivityServiceClient(server.client).RetryImport(t.Context(), &pb.RetryImportRequest{
		ClientId: server.clientID, ItemId: testHash, IssueId: failure.GetId(),
	}); err != nil {
		t.Fatal(err)
	}
	server.waitDeleted(t, testHash)
	if tries, issues := attempts(), server.issues(t); tries != 1 || len(issues) != 0 {
		t.Fatalf("settling credited pack: normalization attempts=%d, issues=%v", tries, issues)
	}
	if got := catalogFiles(); !slices.Equal(got, []int32{fileID, 0, 0, 0, 0, 0, 0}) {
		t.Errorf("episode file IDs after deletion=%v; only E01 should retain the original file %d", got, fileID)
	}
	server.history(t, testHash+"/S1E1")
}

// Offer the same quality single for every episode to the real RSS evaluator.
// Record the enclosures it actually fetches. The feed deliberately serves no
// torrent payload: observing a winner needs no Add, tracker or external peer.
func (server *importServer) offerReleases(t *testing.T, rss bool, titles ...string) func() []string {
	t.Helper()
	var mu sync.Mutex
	var fetched []string
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			mu.Lock()
			fetched = append(fetched, r.URL.Path)
			mu.Unlock()
			http.Error(w, "fixture has no payload", http.StatusGone)
			return
		}
		if r.URL.Query().Get("t") == "caps" {
			fmt.Fprint(w, "<caps/>")
			return
		}
		fmt.Fprint(w, "<rss><channel>")
		for i, title := range titles {
			fmt.Fprintf(w, `<item><title>%s</title><enclosure url="/%d.torrent" type="application/x-bittorrent"/></item>`, html.EscapeString(title), i+1)
		}
		fmt.Fprint(w, "</channel></rss>")
	}))
	t.Cleanup(feed.Close)
	idx := rpc.NewIndexerServiceClient(server.client)
	created, err := idx.CreateTorznabIndexer(t.Context(), &pb.CreateTorznabIndexerRequest{Name: "Local offers", Rss: &rss, Settings: &pb.TorznabSettings{Url: feed.URL}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = idx.UpdateIndexer(t.Context(), &pb.UpdateIndexerRequest{Id: created.GetIndexer().GetId(), Enabled: new(true)}); err != nil {
		t.Fatal(err)
	}
	return func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(fetched) }
}

func (server *importServer) checkRSSWinners(t *testing.T, offers, want []string) {
	t.Helper()
	fetches := server.offerReleases(t, true, offers...)
	tasks := rpc.NewTaskServiceClient(server.client)
	prior := waitForLibraryTask(t, server.app.done, tasks, "rss.sync", time.Time{})
	if _, err := tasks.RunTask(t.Context(), &pb.RunTaskRequest{Name: "rss.sync"}); err != nil {
		t.Fatal(err)
	}
	server.wait(t, "RSS winner fetches finished", func() bool {
		r, err := tasks.ListTasks(t.Context(), &pb.ListTasksRequest{})
		if err != nil {
			t.Fatal(err)
		}
		for _, task := range r.GetTasks() {
			if task.GetName() == "rss.sync" && task.GetState() == pb.TaskState_TASK_STATE_IDLE && task.GetFinishedAt().AsTime().After(prior) {
				return true
			}
		}
		return false
	})
	fetched := fetches()
	slices.Sort(fetched)
	if !slices.Equal(fetched, want) {
		t.Fatalf("enclosures fetched for singles=%v; want %v", fetched, want)
	}
}
