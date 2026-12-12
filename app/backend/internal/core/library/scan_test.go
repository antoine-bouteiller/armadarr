package library

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

type scanMetadata struct {
	Metadata
	movies map[int]MovieMetadata
	calls  []int
}

func (m *scanMetadata) Movie(_ context.Context, id int, _ string) (MovieMetadata, error) {
	m.calls = append(m.calls, id)
	movie, ok := m.movies[id]
	if !ok {
		return MovieMetadata{}, ErrMetadataNotFound
	}
	return movie, nil
}

func scanMovie(title string) MovieMetadata {
	return MovieMetadata{TitleMetadata: TitleMetadata{Title: title, Year: 2012, OriginalLanguage: "hi"}}
}

type probeFunc func(context.Context, string) (ffprobe.Snapshot, error)

func (f probeFunc) Probe(ctx context.Context, file *os.File) (ffprobe.Snapshot, error) {
	return f(ctx, file.Name())
}

func goodScanProbe(context.Context, string) (ffprobe.Snapshot, error) {
	return ffprobe.Snapshot{Container: "matroska"}, nil
}

func scanRootForTest(t *testing.T, catalog *Library, kind MediaKind) RootFolder {
	t.Helper()
	root, err := catalog.AddRootFolder(t.Context(), kind, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func startScanManager(t *testing.T, pool *pgxpool.Pool, catalog *Library) *tasks.Manager {
	t.Helper()
	manager := tasks.NewManager(tasks.NewStore(pool))
	catalog.RegisterJobs(manager)
	// Leave both jobs parked until a request; refresh must not call the scan fixtures.
	exec(t, pool, `INSERT INTO task_runs (name,started_at,finished_at,failures) VALUES
		('library.scan',now(),now(),0), ('library.refresh',now(),now(),0)`)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- manager.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return manager
}

func requestScan(t *testing.T, manager *tasks.Manager, handle *tasks.Handle) {
	t.Helper()
	before, err := handle.Status(t.Context())
	if err != nil || !manager.Request("library.scan") {
		t.Fatalf("request scan: %v", err)
	}
	waitScan(t, handle, before.FinishedAt)
}

func waitScan(t *testing.T, handle *tasks.Handle, after time.Time) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		status, err := handle.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if status.State == tasks.Idle && status.FinishedAt.After(after) {
			if status.Failure != nil {
				t.Fatalf("scan failed: %+v", status.Failure)
			}
			return
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("scan did not finish")
		}
	}
}

func TestScanAddsMoviesWithFallbackProfileAndDoesNotRewriteUnchangedRows(t *testing.T) {
	pool := newPool(t)
	insertProfile(t, pool, "movie", "B")
	profile := insertProfile(t, pool, "movie", "A")
	metadata := &scanMetadata{movies: map[int]MovieMetadata{87827: scanMovie("Life of Pi"), 11: scanMovie("Two Files"), 12: scanMovie("Unlabelled")}}
	issueStore := tasks.NewStore(pool)
	catalog := New(NewStore(pool), Dependencies{Metadata: metadata, Prober: probeFunc(goodScanProbe), TaskStore: issueStore})
	root := scanRootForTest(t, catalog, MediaMovie)
	if err := catalog.UpdateAddDefaults(t.Context(), AddDefaults{Movie: MovieDefaults{QualityProfileID: 9000}}); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"Life of Pi (2012) {tmdb-87827}/Life of Pi (2012).mkv", "Two Files (2001) {tmdb-11}/one.mkv", "Two Files (2001) {tmdb-11}/two.mkv", "Unlabelled {tmdb-12}/0e895c37245186812cb08aab1529cf8ee389dd05.mkv"} {
		writeScanFile(t, root.Path, file)
	}
	for _, folder := range []string{"Notes", "Gone {tmdb-999999}"} {
		if err := os.Mkdir(filepath.Join(root.Path, folder), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	var movieCount int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM movies WHERE quality_profile_id=$1`, profile).Scan(&movieCount); err != nil || movieCount != 3 {
		t.Fatalf("movies on fallback profile = %d, %v; want 3", movieCount, err)
	}
	var title, language string
	if err := pool.QueryRow(t.Context(), `SELECT title,original_language FROM movies WHERE tmdb_id=87827`).Scan(&title, &language); err != nil || title != "Life of Pi" || language != "hi" {
		t.Fatalf("stored title = %s/%s, %v", title, language, err)
	}
	var files int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM media_files`).Scan(&files); err != nil || files != 2 {
		t.Fatalf("movie files = %d, %v; want 2", files, err)
	}
	var unlabelled int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM media_files f JOIN movies m ON m.id=f.movie_id WHERE m.tmdb_id=12
		AND f.quality='Unknown' AND f.quality_revision=1 AND f.release_group IS NULL AND f.edition IS NULL`).Scan(&unlabelled); err != nil || unlabelled != 1 {
		t.Fatalf("unlabelled file with fallback quality = %d, %v", unlabelled, err)
	}
	if err := os.Mkdir(filepath.Join(root.Path, "Copy {tmdb-87827}"), 0o700); err != nil {
		t.Fatal(err)
	}
	requestScan(t, manager, catalog.scanJob)
	checkScanIssues(t, issueStore, root, map[string]string{"Notes": "unmatched_folder", "Gone {tmdb-999999}": "unmatched_folder", "Copy {tmdb-87827}": "duplicate", "Two Files (2001) {tmdb-11}": "ambiguous"})
	before := scanRowVersions(t, pool)
	metadata.calls = nil
	requestScan(t, manager, catalog.scanJob)
	if !slices.Equal(metadata.calls, []int{999999}) {
		t.Errorf("metadata reads on unchanged scan = %v", metadata.calls)
	}
	if after := scanRowVersions(t, pool); before != after {
		t.Errorf("unchanged rescan rewrote catalog/issue rows: before %s, after %s", before, after)
	}
	metadata.movies[999999] = scanMovie("Found")
	if err := os.Remove(filepath.Join(root.Path, "Notes")); err != nil {
		t.Fatal(err)
	}
	requestScan(t, manager, catalog.scanJob)
	checkScanIssues(t, issueStore, root, map[string]string{"Copy {tmdb-87827}": "duplicate", "Two Files (2001) {tmdb-11}": "ambiguous"})
	if err := pool.QueryRow(t.Context(), `SELECT title FROM movies WHERE tmdb_id=999999`).Scan(&title); err != nil || title != "Found" {
		t.Fatalf("retry did not catalog title: %s, %v", title, err)
	}
}

func scanRowVersions(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var versions string
	if err := pool.QueryRow(t.Context(), `SELECT concat(
		(SELECT string_agg(concat(id,':',xmin), ',' ORDER BY id) FROM movies), ';',
		(SELECT string_agg(concat(id,':',xmin), ',' ORDER BY id) FROM media_files), ';',
		(SELECT string_agg(concat(id,':',xmin), ',' ORDER BY id) FROM issues))`).Scan(&versions); err != nil {
		t.Fatal(err)
	}
	return versions
}

func checkScanIssues(t *testing.T, store *tasks.Store, root RootFolder, want map[string]string) {
	t.Helper()
	issues, err := store.ListIssues(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, issue := range issues {
		if issue.Source != "library.scan" || (issue.Scope != fmt.Sprint(root.ID) && issue.Scope != fmt.Sprintf("%d/titles", root.ID)) {
			continue
		}
		got[strings.TrimPrefix(strings.TrimPrefix(issue.Subject, root.Path), string(filepath.Separator))] = string(issue.Reason)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("scan issues = %v; want %v", got, want)
	}
}

func TestRootEmptyingAfterListingDoesNotDiscardFilesOrIssues(t *testing.T) {
	pool := newPool(t)
	profile := insertProfile(t, pool, "movie", "Movies")
	store := tasks.NewStore(pool)
	catalog := New(NewStore(pool), Dependencies{TaskStore: store})
	root := scanRootForTest(t, catalog, MediaMovie)
	present := filepath.Join(root.Path, "Notes")
	if err := os.Mkdir(present, 0o700); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(root.Path, "Missing")
	movieID := insertMovie(t, pool, profile, 1, missing)
	exec(t, pool, `INSERT INTO media_files (movie_id,path,size_bytes,modified_at,quality,quality_revision,added_at)
		VALUES ($1,$2,1,now(),'Unknown',1,now())`, movieID, filepath.Join(missing, "Film.mkv"))
	if err := store.Reporter("library.scan").Reconcile(t.Context(), fmt.Sprintf("%d/titles", root.ID), []tasks.Issue{
		{Subject: present, Reason: "unmatched_folder"},
	}); err != nil {
		t.Fatal(err)
	}
	runScanAcrossListing(t, pool, catalog, func() {
		if err := os.Remove(present); err != nil {
			t.Fatal(err)
		}
		// Make the directory timestamp difference explicit on filesystems with coarse mtimes.
		now := time.Now().Add(time.Minute)
		if err := os.Chtimes(root.Path, now, now); err != nil {
			t.Fatal(err)
		}
	})
	waitScan(t, catalog.scanJob, time.Time{})
	if got := movieFileID(t, pool, movieID); got == 0 {
		t.Error("a root emptied after listing lost a catalogued file")
	}
	checkScanIssues(t, store, root, map[string]string{"": "root_folder_empty", "Notes": "unmatched_folder"})
	if issue := scanIssueForSubject(t, store, scanTaskName, root.Path); len(issue.Params) != 0 {
		t.Fatalf("empty root issue has params %v, want none", issue.Params)
	}
}

func TestScanDoesNotRecreateCatalogOrIssuesAfterRootUnregistered(t *testing.T) {
	pool := newPool(t)
	profile := insertProfile(t, pool, "movie", "Movies")
	metadata := &scanMetadata{movies: map[int]MovieMetadata{1: scanMovie("One"), 2: scanMovie("Two")}}
	store := tasks.NewStore(pool)
	catalog := New(NewStore(pool), Dependencies{Metadata: metadata, Prober: probeFunc(goodScanProbe), TaskStore: store})
	root := scanRootForTest(t, catalog, MediaMovie)
	var files []string
	for _, tmdbID := range []int32{1, 2} {
		folder := fmt.Sprintf("Movie {tmdb-%d}", tmdbID)
		files = append(files, writeScanFile(t, root.Path, filepath.Join(folder, "Film.mkv")))
		id := insertMovie(t, pool, profile, tmdbID, filepath.Join(root.Path, folder))
		if err := store.Reporter("library.refresh").Reconcile(t.Context(), fmt.Sprintf("movie/%d", id), []tasks.Issue{
			{Subject: "metadata", Reason: "tmdb_not_found"},
		}); err != nil {
			t.Fatal(err)
		}
	}
	notes := writeScanFile(t, root.Path, "notes.txt")
	reporter := store.Reporter("library.scan")
	for scope, issue := range map[string]tasks.Issue{
		fmt.Sprint(root.ID):               {Subject: root.Path, Reason: "root_folder_empty"},
		fmt.Sprintf("%d/titles", root.ID): {Subject: notes, Reason: "unexpected_file"},
	} {
		if err := reporter.Reconcile(t.Context(), scope, []tasks.Issue{issue}); err != nil {
			t.Fatal(err)
		}
	}
	checkDeleted := func() {
		t.Helper()
		if roots, err := catalog.ListRootFolders(t.Context()); err != nil || len(roots) != 0 {
			t.Fatalf("root still registered: %v, %v", roots, err)
		}
		if movies, err := catalog.ListMovies(t.Context()); err != nil || len(movies) != 0 {
			t.Fatalf("removed root still has titles: %v, %v", movies, err)
		}
		if issues, err := store.ListIssues(t.Context(), true); err != nil || len(issues) != 0 {
			t.Fatalf("removed root still has issues: %v, %v", issues, err)
		}
		for _, path := range append(files, notes) {
			if data, err := os.ReadFile(path); err != nil || string(data) != "fixture" { //nolint:gosec // only paths written by this test
				t.Fatalf("unregistration changed %q: %q, %v", path, data, err)
			}
		}
	}
	runScanAcrossListing(t, pool, catalog, func() {
		if err := catalog.DeleteRootFolder(t.Context(), root.ID); err != nil {
			t.Fatal(err)
		}
		checkDeleted()
	})
	waitScan(t, catalog.scanJob, time.Time{})
	if len(metadata.calls) != 0 {
		t.Fatalf("scan looked up titles after unregister: %v", metadata.calls)
	}
	checkDeleted()
}

func runScanAcrossListing(t *testing.T, pool *pgxpool.Pool, catalog *Library, mutate func()) {
	t.Helper()
	ready, resume := make(chan struct{}), make(chan struct{})
	manager := tasks.NewManager(tasks.NewStore(pool))
	handle := manager.Register(tasks.Job{Name: "library.scan", Schedule: scanSchedule, Run: func(ctx context.Context, report *tasks.Report) error {
		listings, err := catalog.listScanRoots(ctx)
		if err != nil {
			return err
		}
		close(ready)
		select {
		case <-resume:
			return catalog.scanListedRoots(ctx, report, listings)
		case <-ctx.Done():
			return ctx.Err()
		}
	}})
	catalog.scanJob = handle
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	done := make(chan error, 1)
	go func() { done <- manager.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("scan did not list its roots")
	}
	mutate()
	close(resume)
}

func movieFileID(t *testing.T, pool *pgxpool.Pool, movieID int32) int32 {
	t.Helper()
	var id int32
	if err := pool.QueryRow(t.Context(), `SELECT COALESCE((SELECT id FROM media_files WHERE movie_id=$1),0)`, movieID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
