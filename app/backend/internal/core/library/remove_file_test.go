package library

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func TestDeleteIssueFileRemovesOnlyUncataloguedScanFiles(t *testing.T) {
	ctx := t.Context()
	pool := newPool(t)
	insertProfile(t, pool, "movie", "Movies")
	metadata := &scanMetadata{movies: map[int]MovieMetadata{1: scanMovie("Movie"), 2: scanMovie("Two")}}
	store := tasks.NewStore(pool)
	catalog := New(NewStore(pool), Dependencies{Metadata: metadata, Prober: probeFunc(goodScanProbe), TaskStore: store})
	root := scanRootForTest(t, catalog, MediaMovie)
	const folder = "Movie (2020) {tmdb-1}"
	video := writeScanFile(t, root.Path, folder+"/Movie.mkv")
	poster := writeScanFile(t, root.Path, folder+"/poster.jpg")
	writeScanFile(t, root.Path, folder+"/Movie.srt")
	notes := writeScanFile(t, root.Path, "notes.txt")
	twoFiles := writeScanFile(t, root.Path, "Two {tmdb-2}/a.mkv")
	writeScanFile(t, root.Path, "Two {tmdb-2}/b.mkv")
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	want := map[string]string{folder + "/poster.jpg": "unexpected_file", folder + "/Movie.srt": "unexpected_file", "notes.txt": "unexpected_file", "Two {tmdb-2}": "ambiguous"}
	checkScanIssues(t, store, root, want)
	if err := store.DismissIssue(ctx, scanIssueForSubject(t, store, scanTaskName, filepath.Join(root.Path, folder, "Movie.srt")).ID); err != nil {
		t.Fatal(err)
	}

	deleteIssueFile := func(subject string) error {
		t.Helper()
		before, err := catalog.scanJob.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		err = catalog.DeleteIssueFile(ctx, scanIssueForSubject(t, store, scanTaskName, subject).ID)
		if err == nil {
			waitScan(t, catalog.scanJob, before.FinishedAt)
		}
		return err
	}
	for _, path := range []string{poster, notes} {
		if err := deleteIssueFile(path); err != nil {
			t.Fatalf("delete %q: %v", path, err)
		}
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%q still exists: %v", path, err)
		}
	}
	delete(want, folder+"/poster.jpg")
	delete(want, "notes.txt")
	checkScanIssues(t, store, root, want)
	if issue := scanIssueForSubject(t, store, scanTaskName, filepath.Join(root.Path, folder, "Movie.srt")); issue.DismissedAt == nil {
		t.Fatalf("deletion restored an unrelated dismissed issue: %+v", issue)
	}

	if err := deleteIssueFile(filepath.Join(root.Path, "Two {tmdb-2}")); !errors.Is(err, ErrFailedPrecondition) {
		t.Fatalf("folder issue: %v", err)
	}
	outside := writeScanFile(t, t.TempDir(), "outside.txt")
	if err := store.Reporter(scanTaskName).Reconcile(ctx, scanTitlesScope(root.ID), []tasks.Issue{
		{Subject: video, Reason: "unexpected_file"}, {Subject: outside, Reason: "unexpected_file"},
	}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{video, outside} {
		if err := deleteIssueFile(path); !errors.Is(err, ErrFailedPrecondition) {
			t.Fatalf("delete %q: %v", path, err)
		}
	}
	for _, path := range []string{video, outside, twoFiles} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("rejected deletion removed %q: %v", path, err)
		}
	}
	if err := catalog.DeleteIssueFile(ctx, 1<<30); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown issue: %v", err)
	}
	if err := store.Reporter("library.refresh").Reconcile(ctx, "movie/1", []tasks.Issue{{Subject: video, Reason: "unexpected_file"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.DeleteIssueFile(ctx, scanIssueForSubject(t, store, "library.refresh", video).ID); !errors.Is(err, ErrFailedPrecondition) {
		t.Fatalf("issue of another source: %v", err)
	}
}

func TestDeleteIssueFileRemovesAmbiguousEpisodeFile(t *testing.T) {
	pool := newPool(t)
	profile := insertProfile(t, pool, "series", "Series")
	store := tasks.NewStore(pool)
	catalog := New(NewStore(pool), Dependencies{Prober: probeFunc(goodScanProbe), TaskStore: store})
	root := scanRootForTest(t, catalog, MediaSeries)
	series := insertSeries(t, pool, profile, 500, filepath.Join(root.Path, "Show"))
	exec(t, pool, `INSERT INTO seasons VALUES ($1,1,true)`, series)
	addRefreshEpisode(t, pool, series, 1, 1, 101, nil)
	first := writeScanFile(t, root.Path, "Show/Season 01/Show - S01E01-A.mkv")
	second := writeScanFile(t, root.Path, "Show/Season 01/Show - S01E01-B.mkv")
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	checkScanIssues(t, store, root, map[string]string{"Show/Season 01/Show - S01E01-B.mkv": "ambiguous"})
	before, err := catalog.scanJob.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.DeleteIssueFile(t.Context(), scanIssueForSubject(t, store, scanTaskName, second).ID); err != nil {
		t.Fatal(err)
	}
	waitScan(t, catalog.scanJob, before.FinishedAt)
	if _, err := os.Lstat(second); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("ambiguous file still exists: %v", err)
	}
	if _, path := scanEpisodeAttachedPath(t, pool, 101); path != first {
		t.Fatalf("episode 1 file = %q, want %q", path, first)
	}
	checkScanIssues(t, store, root, map[string]string{})
}
