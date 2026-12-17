package library

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

func TestScanReplacesMovieFilesAndRetriesFailedSnapshots(t *testing.T) {
	pool := newPool(t)
	insertProfile(t, pool, "movie", "Movies")
	metadata := &scanMetadata{movies: map[int]MovieMetadata{1: scanMovie("Film")}}
	store := tasks.NewStore(pool)
	calls := 0
	prober := probeFunc(func(_ context.Context, _ string) (ffprobe.Snapshot, error) {
		calls++
		switch calls {
		case 1:
			return ffprobe.Snapshot{Container: "matroska", Tracks: []ffprobe.Track{
				{Kind: "video", Codec: "hevc"}, {Index: 1, Kind: "audio", Language: "jpn"}, {Index: 2, Kind: "subtitle", Forced: true},
			}}, nil
		case 2:
			return ffprobe.Snapshot{}, errors.New("probe could not read replacement")
		default:
			return ffprobe.Snapshot{Container: "matroska", Tracks: []ffprobe.Track{{Kind: "video", Codec: "av1"}}}, nil
		}
	})
	catalog := New(NewStore(pool), Dependencies{Metadata: metadata, Prober: prober, TaskStore: store})
	root := scanRootForTest(t, catalog, MediaMovie)
	const folder = "Movie (2020) {tmdb-1}"
	const stem = folder + "/Movie (2020) {tmdb-1}"
	video := writeScanFile(t, root.Path, stem+".mkv")
	french := writeScanFile(t, root.Path, stem+".fr.forced.srt")
	english := writeScanFile(t, root.Path, stem+".en.sdh.srt")
	for _, name := range []string{stem + ".srt", folder + "/poster.jpg", folder + "/.DS_Store", folder + "/Extras/behind.mkv", "notes.txt"} {
		writeScanFile(t, root.Path, name)
	}
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	movie := scanTitleID(t, pool, MediaMovie, 1)
	readMovie := func() Movie {
		t.Helper()
		detail, err := catalog.GetMovie(t.Context(), movie)
		if err != nil || !detail.HasFile || detail.File == nil || detail.File.Path != video {
			t.Fatalf("movie detail = %+v, %v", detail, err)
		}
		return detail
	}
	firstFile := readMovie().File
	first, snapshot := firstFile.ID, firstFile.Snapshot
	if snapshot == nil || snapshot.Container != "matroska" || len(snapshot.Tracks) != 3 || snapshot.Tracks[0].Codec != "hevc" || snapshot.Tracks[1].Language != "jpn" || !snapshot.Tracks[2].Forced {
		t.Fatalf("first file probe: %+v", snapshot)
	}
	if subs := firstFile.Subtitles; len(subs) != 2 || subs[0].Path != english || subs[0].Language != "en" || subs[0].Origin != "external" || subs[0].Forced || !subs[0].HearingImpaired ||
		subs[1].Path != french || subs[1].Language != "fr" || subs[1].Origin != "external" || !subs[1].Forced || subs[1].HearingImpaired || subs[1].Format != "subrip" {
		t.Fatalf("movie sidecars = %+v", subs)
	}
	var sidecarCount int
	unexpected := map[string]string{stem + ".srt": "unexpected_file", folder + "/poster.jpg": "unexpected_file", "notes.txt": "unexpected_file"}
	checkScanIssues(t, store, root, unexpected)
	requestScan(t, manager, catalog.scanJob)
	if current := readMovie().File.ID; current != first || calls != 1 {
		t.Fatalf("unchanged file id = %d, %d probe calls; want %d, 1", current, calls, first)
	}

	exec(t, pool, `UPDATE subtitle_files SET origin='provider', provider='opensubtitlescom',
		provider_subtitle_id='42', verdict='invalid' WHERE media_file_id=$1`, first)
	const changedSubtitle = "longer subtitle bytes"
	if err := os.WriteFile(english, []byte(changedSubtitle), 0o600); err != nil {
		t.Fatal(err)
	}
	requestScan(t, manager, catalog.scanJob)
	var updated bool
	if err := pool.QueryRow(t.Context(), `SELECT origin='external' AND provider IS NULL AND provider_subtitle_id IS NULL
		AND verdict IS NULL AND size_bytes=$2 FROM subtitle_files WHERE path=$1`, english, int64(len(changedSubtitle))).Scan(&updated); err != nil || !updated || calls != 1 {
		t.Fatalf("scan did not reset changed sidecar or triggered a new probe: updated %t, probes %d, err %v", updated, calls, err)
	}
	if err := os.WriteFile(video, []byte("replacement video bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	requestScan(t, manager, catalog.scanJob)
	detail := readMovie()
	replaced, snapshot := detail.File.ID, detail.File.Snapshot
	if replaced == first || snapshot != nil || calls != 2 {
		t.Fatalf("replaced file id = %d, snapshot %+v, probes %d; old id %d", replaced, snapshot, calls, first)
	}
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM subtitle_files WHERE origin='external' AND media_file_id=$1`, replaced).Scan(&sidecarCount); err != nil || sidecarCount != 2 {
		t.Fatalf("sidecar origins after replacement = %d, %v", sidecarCount, err)
	}
	unexpected[stem+".mkv"] = "probe_failed"
	checkScanIssues(t, store, root, unexpected)
	if len(detail.Issues) != 3 || !slices.ContainsFunc(detail.Issues, func(issue tasks.StoredIssue) bool { return issue.Subject == video && issue.Reason == "probe_failed" }) {
		t.Fatalf("movie issues included unrelated root files or missed failure: %+v", detail.Issues)
	}
	if !slices.ContainsFunc(detail.Issues, func(issue tasks.StoredIssue) bool {
		return issue.Subject == filepath.Join(root.Path, folder, "poster.jpg") && issue.Params["location"] == "title"
	}) {
		t.Fatalf("movie issues did not identify an unexpected file in the title folder: %+v", detail.Issues)
	}

	if err := os.Remove(french); err != nil {
		t.Fatal(err)
	}
	requestScan(t, manager, catalog.scanJob)
	delete(unexpected, stem+".mkv")
	checkScanIssues(t, store, root, unexpected)
	detail = readMovie()
	if snapshot := detail.File.Snapshot; detail.File.ID != replaced || snapshot == nil || len(snapshot.Tracks) != 1 || snapshot.Tracks[0].Codec != "av1" || calls != 3 {
		t.Fatalf("retry probe: file id %d, snapshot %+v, calls %d", detail.File.ID, snapshot, calls)
	}
	if slices.ContainsFunc(detail.Issues, func(issue tasks.StoredIssue) bool { return issue.Reason == "probe_failed" }) {
		t.Fatalf("movie retained a resolved failure: %+v", detail.Issues)
	}
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM subtitle_files WHERE path=$1`, french).Scan(&sidecarCount); err != nil || sidecarCount != 0 {
		t.Fatalf("removed sidecar rows = %d, %v", sidecarCount, err)
	}
	if err := os.Remove(video); err != nil {
		t.Fatal(err)
	}
	requestScan(t, manager, catalog.scanJob)
	if movieFileID(t, pool, movie) != 0 {
		t.Fatal("removed movie file is still catalogued")
	}
	const renamed = "Renamed {tmdb-1}"
	newPath := filepath.Join(root.Path, renamed)
	if err := os.Rename(filepath.Join(root.Path, folder), newPath); err != nil {
		t.Fatal(err)
	}
	requestScan(t, manager, catalog.scanJob)
	assertScanTitlePath(t, pool, movie, newPath)
	if len(metadata.calls) != 1 || calls != 3 {
		t.Fatalf("unnecessary lookup on move: metadata %v, probes %d", metadata.calls, calls)
	}
}

func TestUnavailableRootKeepsDismissedIssuesAndPreventsMovesFromAnotherRoot(t *testing.T) {
	pool := newPool(t)
	insertProfile(t, pool, "movie", "Movies")
	metadata := &scanMetadata{movies: map[int]MovieMetadata{1: scanMovie("One"), 2: scanMovie("Two"), 3: scanMovie("Three")}}
	store := tasks.NewStore(pool)
	catalog := New(NewStore(pool), Dependencies{Metadata: metadata, Prober: probeFunc(goodScanProbe), TaskStore: store})
	old := scanRootForTest(t, catalog, MediaMovie)
	other := scanRootForTest(t, catalog, MediaMovie)
	for _, folder := range []string{"One {tmdb-1}", "Two {tmdb-2}", "Three {tmdb-3}"} {
		writeScanFile(t, old.Path, folder+"/Film.mkv")
	}
	if err := os.Mkdir(filepath.Join(old.Path, "Notes"), 0o700); err != nil {
		t.Fatal(err)
	}
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	movie := scanTitleID(t, pool, MediaMovie, 1)
	file := movieFileID(t, pool, movie)
	if file == 0 {
		t.Fatal("fixture movie did not get a file")
	}
	notes := scanIssueForSubject(t, store, "library.scan", filepath.Join(old.Path, "Notes"))
	if err := store.DismissIssue(t.Context(), notes.ID); err != nil {
		t.Fatal(err)
	}
	saved := filepath.Join(t.TempDir(), "offline")
	if err := os.Rename(old.Path, saved); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(old.Path, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"empty", "denied", "missing"} {
		switch state {
		case "denied":
			if err := os.Chmod(old.Path, 0); err != nil {
				t.Fatal(err)
			}
		case "missing":
			if err := os.Remove(old.Path); err != nil {
				t.Fatal(err)
			}
			writeScanFile(t, other.Path, "Duplicate {tmdb-1}/Film.mkv")
		}
		requestScan(t, manager, catalog.scanJob)
		reason := "root_folder_unreadable"
		if state == "empty" || (state == "denied" && os.Geteuid() == 0) {
			reason = "root_folder_empty"
		}
		checkScanIssues(t, store, old, map[string]string{"": reason, "Notes": "unmatched_folder"})
		if state == "denied" && os.Geteuid() != 0 {
			issue := scanIssueForSubject(t, store, "library.scan", old.Path)
			if issue.Params["error"] != "permission denied" {
				t.Fatalf("scan issue for %q has params %v, want permission denied", old.Path, issue.Params)
			}
		}
		if current := scanIssueForSubject(t, store, "library.scan", notes.Subject); current.ID != notes.ID || current.DismissedAt == nil {
			t.Fatalf("dismissed issue changed: %+v", current)
		}
		if current := movieFileID(t, pool, movie); current != file {
			t.Fatalf("unavailable root changed file row from %d to %d", file, current)
		}
		var titles, files int
		if err := pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM movies),(SELECT count(*) FROM media_files)`).Scan(&titles, &files); err != nil || titles != 3 || files != 3 {
			t.Fatalf("unavailable root: titles %d, files %d, err %v", titles, files, err)
		}
	}
	checkScanIssues(t, store, other, map[string]string{"Duplicate {tmdb-1}": "duplicate"})
	assertScanTitlePath(t, pool, movie, filepath.Join(old.Path, "One {tmdb-1}"))
	if err := os.Rename(saved, old.Path); err != nil {
		t.Fatal(err)
	}
	requestScan(t, manager, catalog.scanJob)
	checkScanIssues(t, store, old, map[string]string{"Notes": "unmatched_folder"})
}

func TestScanReportsPermissionDeniedForRoot(t *testing.T) {
	pool := newPool(t)
	store := tasks.NewStore(pool)
	catalog := New(NewStore(pool), Dependencies{TaskStore: store})
	root := RootFolder{Kind: MediaMovie, Path: "/mnt/usb/movies"}
	if err := pool.QueryRow(t.Context(), `INSERT INTO root_folders (media_kind, path) VALUES ($1, $2) RETURNING id`, root.Kind, root.Path).Scan(&root.ID); err != nil {
		t.Fatal(err)
	}
	manager := tasks.NewManager(store)
	handle := manager.Register(tasks.Job{Name: scanTaskName, Schedule: scanSchedule, Run: func(ctx context.Context, report *tasks.Report) error {
		listing := &scanRootListing{root: root, err: &fs.PathError{Op: "open", Path: root.Path, Err: syscall.EACCES}}
		return catalog.scanListedRoots(ctx, report, []*scanRootListing{listing})
	}})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- manager.Run(ctx) }()
	requestScan(t, manager, handle)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	issue := scanIssueForSubject(t, store, scanTaskName, root.Path)
	if issue.Reason != "root_folder_unreadable" || len(issue.Params) != 1 || issue.Params["error"] != "permission denied" {
		t.Fatalf("scan issue for %q = %+v, want root_folder_unreadable with permission denied", root.Path, issue)
	}
}

func TestMatchFolderKeepsDiskPathsAndRequestsScan(t *testing.T) {
	pool := newPool(t)
	insertProfile(t, pool, "movie", "Default")
	profile := insertProfile(t, pool, "movie", "Selected")
	metadata := &scanMetadata{movies: map[int]MovieMetadata{87827: scanMovie("Life of Pi")}}
	store := tasks.NewStore(pool)
	catalog := New(NewStore(pool), Dependencies{Metadata: metadata, TaskStore: store, Prober: probeFunc(goodScanProbe)})
	root := scanRootForTest(t, catalog, MediaMovie)
	const folder = "Life of Pi (2012)"
	video := writeScanFile(t, root.Path, folder+"/Life of Pi (2012).mkv")
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	checkScanIssues(t, store, root, map[string]string{folder: "unmatched_folder"})
	if len(metadata.calls) != 0 {
		t.Fatalf("scan looked up folder without token: %v", metadata.calls)
	}
	match := func(name string) int32 {
		t.Helper()
		before, err := catalog.scanJob.Status(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		movie, err := catalog.MatchFolder(t.Context(), MatchFolderRequest{RootFolderID: root.ID, FolderName: name, TMDBID: 87827, QualityProfileID: profile})
		if err != nil {
			t.Fatal(err)
		}
		waitScan(t, catalog.scanJob, before.FinishedAt)
		checkScanIssues(t, store, root, map[string]string{})
		return movie
	}
	movie := match(folder)
	assertScanTitlePath(t, pool, movie, filepath.Join(root.Path, folder))
	var storedProfile int32
	var filePath string
	if err := pool.QueryRow(t.Context(), `SELECT m.quality_profile_id,f.path FROM movies m JOIN media_files f ON f.movie_id=m.id WHERE m.id=$1`, movie).Scan(&storedProfile, &filePath); err != nil || storedProfile != profile || filePath != video {
		t.Fatalf("matched movie profile %d, file path %q, err %v", storedProfile, filePath, err)
	}
	if _, err := os.Stat(video); err != nil {
		t.Fatal(err)
	}
	const renamed = "Life of Pi"
	newPath := filepath.Join(root.Path, renamed)
	if err := os.Rename(filepath.Join(root.Path, folder), newPath); err != nil {
		t.Fatal(err)
	}
	requestScan(t, manager, catalog.scanJob)
	checkScanIssues(t, store, root, map[string]string{folder: "title_folder_missing", renamed: "unmatched_folder"})
	if moved := match(renamed); moved != movie {
		t.Fatalf("match after rename changed ID %d to %d", movie, moved)
	}
	assertScanTitlePath(t, pool, movie, newPath)
	if len(metadata.calls) != 1 {
		t.Fatalf("metadata requests after folder match and move: %v", metadata.calls)
	}
}

func TestProbeDoesNotHoldCatalogLockOrSaveAStaleSnapshot(t *testing.T) {
	pool := newPool(t)
	insertProfile(t, pool, "movie", "Movies")
	metadata := &scanMetadata{movies: map[int]MovieMetadata{1: scanMovie("Film")}}
	entered, resume := make(chan struct{}), make(chan struct{})
	prober := probeFunc(func(ctx context.Context, _ string) (ffprobe.Snapshot, error) {
		close(entered)
		select {
		case <-resume:
			return ffprobe.Snapshot{Container: "original"}, nil
		case <-ctx.Done():
			return ffprobe.Snapshot{}, ctx.Err()
		}
	})
	catalog := New(NewStore(pool), Dependencies{Metadata: metadata, Prober: prober})
	root := scanRootForTest(t, catalog, MediaMovie)
	video := writeScanFile(t, root.Path, "Film {tmdb-1}/Film.mkv")
	manager := startScanManager(t, pool, catalog)
	before, err := catalog.scanJob.Status(t.Context())
	if err != nil || !manager.Request("library.scan") {
		t.Fatalf("request scan: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("scan did not reach probe")
	}
	// Update a setting that acquires the shared lock; a probe must not block it.
	available := make(chan error, 1)
	go func() {
		available <- catalog.UpdateAddDefaults(ctx, AddDefaults{Movie: MovieDefaults{MinimumAvailability: AvailabilityAnnounced}})
	}()
	select {
	case err := <-available:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("probe held the catalog lock")
	}
	if err := os.WriteFile(video, []byte("the media changed during the probe"), 0o600); err != nil {
		t.Fatal(err)
	}
	close(resume)
	waitScan(t, catalog.scanJob, before.FinishedAt)
	movie := scanTitleID(t, pool, MediaMovie, 1)
	if _, snapshot := readMovieScan(t, pool, movie); snapshot != nil {
		t.Fatalf("saved snapshot after disk file changed: %+v", snapshot)
	}
}

func readMovieScan(t *testing.T, pool *pgxpool.Pool, movie int32) (int32, *ffprobe.Snapshot) {
	t.Helper()
	var id int32
	var data *string
	if err := pool.QueryRow(t.Context(), `SELECT id,media_info FROM media_files WHERE movie_id=$1`, movie).Scan(&id, &data); err != nil {
		t.Fatal(err)
	}
	if data == nil {
		return id, nil
	}
	var snapshot ffprobe.Snapshot
	if err := json.Unmarshal([]byte(*data), &snapshot); err != nil {
		t.Fatal(err)
	}
	return id, &snapshot
}

func scanTitleID(t *testing.T, pool *pgxpool.Pool, kind MediaKind, tmdbID int32) int32 {
	t.Helper()
	query := `SELECT id FROM movies WHERE tmdb_id=$1`
	if kind == MediaSeries {
		query = `SELECT id FROM series WHERE tmdb_id=$1`
	}
	var id int32
	if err := pool.QueryRow(t.Context(), query, tmdbID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func assertScanTitlePath(t *testing.T, pool *pgxpool.Pool, movie int32, path string) {
	t.Helper()
	var actual string
	if err := pool.QueryRow(t.Context(), `SELECT path FROM movies WHERE id=$1`, movie).Scan(&actual); err != nil || actual != path {
		t.Fatalf("movie %d: path %q, want %q, err %v", movie, actual, path, err)
	}
}

func scanIssueForSubject(t *testing.T, store *tasks.Store, source tasks.IssueSource, subject string) tasks.StoredIssue {
	t.Helper()
	issues, err := store.ListIssues(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range issues {
		if issue.Source == source && issue.Subject == subject {
			return issue
		}
	}
	t.Fatalf("issue %s %q not found", source, subject)
	return tasks.StoredIssue{}
}

func TestAddingRootRequestsScanAndOnlyAbsentTitleFolderRaisesMissingIssue(t *testing.T) {
	pool := newPool(t)
	insertProfile(t, pool, "movie", "Movies")
	metadata := &scanMetadata{movies: map[int]MovieMetadata{1: scanMovie("Previously Present"), 2: scanMovie("Always Empty")}}
	for id, movie := range metadata.movies {
		movie.DigitalReleaseOn = new(time.Date(2012, 12, 3, 0, 0, 0, 0, time.UTC))
		metadata.movies[id] = movie
	}
	store := tasks.NewStore(pool)
	catalog := New(NewStore(pool), Dependencies{Metadata: metadata, TaskStore: store, Prober: probeFunc(goodScanProbe), Now: func() time.Time { return refreshClock }})
	manager := startScanManager(t, pool, catalog)
	path := t.TempDir()
	writeScanFile(t, path, "Previously Present {tmdb-1}/Film.mkv")
	if err := os.Mkdir(filepath.Join(path, "Always Empty {tmdb-2}"), 0o700); err != nil {
		t.Fatal(err)
	}
	before, err := catalog.scanJob.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	root, err := catalog.AddRootFolder(t.Context(), MediaMovie, path)
	if err != nil {
		t.Fatal(err)
	}
	waitScan(t, catalog.scanJob, before.FinishedAt)
	present := scanTitleID(t, pool, MediaMovie, 1)
	empty := scanTitleID(t, pool, MediaMovie, 2)
	if movieFileID(t, pool, present) == 0 || movieFileID(t, pool, empty) != 0 {
		t.Fatal("new root did not scan present and empty titles")
	}
	folder := filepath.Join(root.Path, "Previously Present {tmdb-1}")
	if err := os.RemoveAll(folder); err != nil {
		t.Fatal(err)
	}
	requestScan(t, manager, catalog.scanJob)
	checkScanIssues(t, store, root, map[string]string{"Previously Present {tmdb-1}": "title_folder_missing"})
	assertScanTitlePath(t, pool, present, folder)
	rows, err := catalog.ListMovies(t.Context())
	if err != nil || len(rows) != 2 || !rows[0].Missing || !rows[1].Missing || rows[0].HasFile || rows[1].HasFile {
		t.Fatalf("absent and empty films should both be missing: %+v, %v", rows, err)
	}
	issue := scanIssueForSubject(t, store, "library.scan", folder)
	if err := store.DismissIssue(t.Context(), issue.ID); err != nil {
		t.Fatal(err)
	}
	if movie, err := catalog.GetMovie(t.Context(), present); err != nil || !movie.Missing || len(movie.Issues) != 1 || movie.Issues[0].ID != issue.ID || movie.Issues[0].DismissedAt == nil {
		t.Fatalf("detail did not join the disappeared folder's issue: %+v, %v", movie, err)
	}
	if movie, err := catalog.GetMovie(t.Context(), empty); err != nil || !movie.Missing || len(movie.Issues) != 0 {
		t.Fatalf("empty title should be missing without issue: %+v, %v", movie, err)
	}
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	requestScan(t, manager, catalog.scanJob)
	checkScanIssues(t, store, root, map[string]string{})
	if movie, err := catalog.GetMovie(t.Context(), present); err != nil || !movie.Missing || movie.HasFile || len(movie.Issues) != 0 {
		t.Fatalf("restoring only a folder should clear issue but stay Missing: %+v, %v", movie, err)
	}
}
