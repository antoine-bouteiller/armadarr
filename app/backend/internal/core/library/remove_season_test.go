package library

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func TestRemoveSeasonRejectsStaleStatAndLinksBeforeDeletingSharedFiles(t *testing.T) {
	ctx := t.Context()
	pool := newPool(t)
	profile := insertProfile(t, pool, "series", "Series")
	catalog := New(NewStore(pool), Dependencies{Prober: probeFunc(goodScanProbe)})
	root := scanRootForTest(t, catalog, MediaSeries)
	id := insertSeries(t, pool, profile, 1, filepath.Join(root.Path, "Show"))
	exec(t, pool, `INSERT INTO seasons VALUES ($1,1,true), ($1,2,true)`, id)
	addRefreshEpisode(t, pool, id, 1, 1, 101, nil)
	video := writeScanFile(t, root.Path, "Show/Season 01/Show - S01E01.mkv")
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	fileID := scanEpisodeFile(t, pool, 101)
	if fileID == nil {
		t.Fatal("scan did not link the video")
	}
	addRefreshEpisode(t, pool, id, 2, 1, 201, fileID)
	exec(t, pool, `UPDATE episodes SET aired_at='2020-01-01' WHERE tvdb_id IN (101,201)`)
	sidecar := writeScanFile(t, root.Path, "Show/Season 01/Show - S01E01.fr.forced.srt")
	preview, err := catalog.PreviewRemoveSeason(ctx, id, 1)
	if err != nil || !preview.SharedVideo || !slices.Equal(preview.Paths, []string{sidecar, video}) {
		t.Fatalf("preview = %+v, %v", preview, err)
	}

	if err := os.WriteFile(video, []byte("different size"), 0o600); err != nil {
		t.Fatal(err)
	}
	checkStale := func(token string) {
		t.Helper()
		if err := catalog.RemoveSeason(ctx, id, 1, token); !errors.Is(err, ErrFailedPrecondition) {
			t.Fatalf("accepted stale preview: %v", err)
		}
		checkSelectedSeasons(t, pool, id, 1, 2)
		for _, path := range []string{video, sidecar} {
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("stale preview touched %q: %v", path, err)
			}
		}
	}
	checkStale(preview.Token)

	mtime := time.Unix(1_700_000_000, 100).UTC()
	if err := os.Chtimes(video, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	preview, err = catalog.PreviewRemoveSeason(ctx, id, 1)
	if err != nil {
		t.Fatal(err)
	}
	// This changes the full mtime but not its PostgreSQL microsecond representation.
	mtime = mtime.Add(200 * time.Nanosecond)
	if err := os.Chtimes(video, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Stat(video); err != nil || !got.ModTime().Equal(mtime) {
		t.Fatalf("fixture needs nanosecond file times: %v, %v", got, err)
	}
	checkStale(preview.Token)

	preview, err = catalog.PreviewRemoveSeason(ctx, id, 1)
	if err != nil {
		t.Fatal(err)
	}
	// Sharing is already true; adding another affected link must still invalidate the token.
	addRefreshEpisode(t, pool, id, 2, 2, 202, fileID)
	checkStale(preview.Token)
	preview, err = catalog.PreviewRemoveSeason(ctx, id, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.RemoveSeason(ctx, id, 1, preview.Token); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{video, sidecar} {
		if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("previewed file %q remains: %v", path, err)
		}
	}
	checkSelectedSeasons(t, pool, id, 2)
	for _, episode := range []int32{101, 201, 202} {
		if file := scanEpisodeFile(t, pool, episode); file != nil {
			t.Fatalf("episode %d retained a link to the deleted file", episode)
		}
	}
	series, err := catalog.GetSeries(ctx, id)
	if err != nil || series.Availability != Missing || series.Seasons[0].Episodes[0].Missing || !series.Seasons[1].Episodes[0].Missing {
		t.Fatalf("removal should mark only retained aired episodes Missing: %+v, %v", series, err)
	}
	if again, err := catalog.Add(ctx, AddRequest{Kind: MediaSeries, TMDBID: 1, Seasons: []int{1}}); err != nil || again != id {
		t.Fatalf("could not reselect removed season: %d, %v", again, err)
	}
	checkSelectedSeasons(t, pool, id, 1, 2)
}

func TestRemoveSeasonKeepsSuccessfulDeletesAndReconcilesFailedPaths(t *testing.T) {
	ctx := t.Context()
	pool := newPool(t)
	profile := insertProfile(t, pool, "series", "Series")
	store := tasks.NewStore(pool)
	catalog := New(NewStore(pool), Dependencies{Prober: probeFunc(goodScanProbe), TaskStore: store})
	root := scanRootForTest(t, catalog, MediaSeries)
	id := insertSeries(t, pool, profile, 1, filepath.Join(root.Path, "Show"))
	exec(t, pool, `INSERT INTO seasons VALUES ($1,1,true)`, id)
	addRefreshEpisode(t, pool, id, 1, 1, 101, nil)
	video := writeScanFile(t, root.Path, "Show/Show - S01E01.mkv")
	sidecar := writeScanFile(t, root.Path, "Show/Show - S01E01.en.srt")
	older := writeScanFile(t, root.Path, "Show/older.srt")
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	if scanEpisodeFile(t, pool, 101) == nil {
		t.Fatal("scan did not link the video")
	}
	if err := store.Reporter("library.remove_season").Reconcile(ctx, fmt.Sprintf("series/%d", id), []tasks.Issue{
		{Subject: older, Reason: "season_delete_failed"},
	}); err != nil {
		t.Fatal(err)
	}
	preview, err := catalog.PreviewRemoveSeason(ctx, id, 1)
	if err != nil {
		t.Fatal(err)
	}
	err = catalog.removeSeason(ctx, id, 1, preview.Token, func(parent *os.Root, name string) error {
		if name == filepath.Base(sidecar) {
			return syscall.EACCES
		}
		return parent.Remove(name)
	})
	if !errors.Is(err, syscall.EACCES) {
		t.Fatalf("partial delete: %v", err)
	}
	if _, err := os.Stat(video); !errors.Is(err, fs.ErrNotExist) || scanEpisodeFile(t, pool, 101) != nil {
		t.Fatalf("failed sidecar deletion prevented video deletion: %v", err)
	}
	if _, err := os.Stat(sidecar); err != nil {
		t.Fatalf("failing sidecar was deleted: %v", err)
	}
	checkSelectedSeasons(t, pool, id)
	current := scanIssueForSubject(t, store, "library.remove_season", sidecar)
	if current.Reason != "season_delete_failed" || current.Scope != fmt.Sprintf("series/%d", id) {
		t.Fatalf("partial failure issue = %+v", current)
	}
	if err := store.Reporter("library.refresh").Reconcile(ctx, fmt.Sprintf("series/%d", id), []tasks.Issue{
		{Subject: "S01E01", Reason: "episode_number_conflict"},
	}); err != nil {
		t.Fatal(err)
	}
	detail, err := catalog.GetSeries(ctx, id)
	if err != nil || !slices.ContainsFunc(detail.Issues, func(issue tasks.StoredIssue) bool { return issue.ID == current.ID }) ||
		!slices.ContainsFunc(detail.Issues, func(issue tasks.StoredIssue) bool {
			return issue.Source == "library.refresh" && issue.Subject == "S01E01"
		}) {
		t.Fatalf("series did not join title-scoped removal and refresh issues: %+v, %v", detail.Issues, err)
	}
	scanIssueForSubject(t, store, "library.remove_season", older)
	requestScan(t, manager, catalog.scanJob)
	checkScanIssues(t, store, root, map[string]string{"Show/Show - S01E01.en.srt": "unexpected_file", "Show/older.srt": "unexpected_file"})
	if err := os.Remove(sidecar); err != nil {
		t.Fatal(err)
	}
	requestScan(t, manager, catalog.scanJob)
	checkScanIssues(t, store, root, map[string]string{"Show/older.srt": "unexpected_file"})
	if got := scanRemovalSubjects(t, store); !slices.Equal(got, []string{older}) {
		t.Fatalf("scan cleared wrong removal issues: %v", got)
	}
	if err := catalog.DeleteTitle(ctx, MediaSeries, id, filepath.Join(root.Path, "Show")); err != nil {
		t.Fatal(err)
	}
	if got := scanRemovalSubjects(t, store); len(got) != 0 {
		t.Fatalf("deleting title left removal issues: %v", got)
	}
}

func TestRemoveSeasonClearsSubtitleIssuesOfRemovedFiles(t *testing.T) {
	ctx := t.Context()
	pool := newPool(t)
	profile := insertProfile(t, pool, "series", "Series")
	store := tasks.NewStore(pool)
	catalog := New(NewStore(pool), Dependencies{Prober: probeFunc(goodScanProbe), TaskStore: store})
	root := scanRootForTest(t, catalog, MediaSeries)
	id := insertSeries(t, pool, profile, 1, filepath.Join(root.Path, "Show"))
	exec(t, pool, `INSERT INTO seasons VALUES ($1,1,true), ($1,2,true)`, id)
	addRefreshEpisode(t, pool, id, 1, 1, 101, nil)
	addRefreshEpisode(t, pool, id, 2, 1, 201, nil)
	removed := writeScanFile(t, root.Path, "Show/Season 01/Show - S01E01.mkv")
	sidecar := writeScanFile(t, root.Path, "Show/Season 01/Show - S01E01.en.srt")
	kept := writeScanFile(t, root.Path, "Show/Season 02/Show - S02E01.mkv")
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	removedID, keptID := scanEpisodeFile(t, pool, 101), scanEpisodeFile(t, pool, 201)
	if removedID == nil || keptID == nil {
		t.Fatal("scan did not link the videos")
	}
	scope := fmt.Sprintf("series/%d", id)
	params := func(file *int32) map[string]string {
		return map[string]string{"media_file_id": fmt.Sprint(*file), "language": "fr"}
	}
	if err := store.Reporter("subtitles.search").Reconcile(ctx, scope, []tasks.Issue{
		{Subject: removed + ".fr.srt", Reason: "missing_subtitle", Params: params(removedID)},
		{Subject: kept + ".fr.srt", Reason: "missing_subtitle", Params: params(keptID)},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Reporter("subtitles.check").Reconcile(ctx, scope, []tasks.Issue{
		{Subject: sidecar, Reason: "unverified_subtitle", Params: params(removedID)},
	}); err != nil {
		t.Fatal(err)
	}

	preview, err := catalog.PreviewRemoveSeason(ctx, id, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.RemoveSeason(ctx, id, 1, preview.Token); err != nil {
		t.Fatal(err)
	}

	issues, err := store.ListIssues(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	var subjects []string
	for _, issue := range issues {
		if issue.Source == "subtitles.search" || issue.Source == "subtitles.check" {
			subjects = append(subjects, issue.Subject)
		}
	}
	if !slices.Equal(subjects, []string{kept + ".fr.srt"}) {
		t.Fatalf("subtitle issues after season removal = %v", subjects)
	}
}

func TestRemoveSeasonPreviewsSidecarsOfAnAbsentVideo(t *testing.T) {
	ctx := t.Context()
	pool := newPool(t)
	profile := insertProfile(t, pool, "series", "Series")
	catalog := New(NewStore(pool), Dependencies{Prober: probeFunc(goodScanProbe)})
	root := scanRootForTest(t, catalog, MediaSeries)
	id := insertSeries(t, pool, profile, 1, filepath.Join(root.Path, "Show"))
	exec(t, pool, `INSERT INTO seasons VALUES ($1,1,true)`, id)
	addRefreshEpisode(t, pool, id, 1, 1, 101, nil)
	video := writeScanFile(t, root.Path, "Show/Show - S01E01.mkv")
	known := writeScanFile(t, root.Path, "Show/Show - S01E01.en.srt")
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	if scanEpisodeFile(t, pool, 101) == nil {
		t.Fatal("scan did not link the video")
	}
	// A stored association is authoritative, regardless of the current sidecar's name.
	renamed := filepath.Join(root.Path, "Show", "manual.srt")
	if err := os.Rename(known, renamed); err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `UPDATE subtitle_files SET path=$1 WHERE path=$2`, renamed, known)
	unknown := writeScanFile(t, root.Path, "Show/Show - S01E01.de.srt")
	if err := os.Remove(video); err != nil {
		t.Fatal(err)
	}
	preview, err := catalog.PreviewRemoveSeason(ctx, id, 1)
	if err != nil || preview.SharedVideo || !slices.Equal(preview.Paths, []string{unknown, renamed}) {
		t.Fatalf("orphan sidecar preview = %+v, %v", preview, err)
	}
	if err := catalog.RemoveSeason(ctx, id, 1, preview.Token); err != nil {
		t.Fatal(err)
	}
	for _, path := range preview.Paths {
		if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("orphan sidecar %q remains: %v", path, err)
		}
	}
	if scanEpisodeFile(t, pool, 101) != nil {
		t.Fatal("confirmed absent video kept an episode link")
	}
}

func TestRemoveSeasonRequiresReadableRootAndConfirmationEvenForEmptySeason(t *testing.T) {
	ctx := t.Context()
	pool := newPool(t)
	profile := insertProfile(t, pool, "series", "Series")
	catalog := New(NewStore(pool), Dependencies{})
	root := scanRootForTest(t, catalog, MediaSeries)
	folder := filepath.Join(root.Path, "Show")
	id := insertSeries(t, pool, profile, 1, folder)
	exec(t, pool, `INSERT INTO seasons VALUES ($1,1,true)`, id)
	if _, err := catalog.PreviewRemoveSeason(ctx, id, 99); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown season: %v", err)
	}
	if _, err := catalog.PreviewRemoveSeason(ctx, id, 1); err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrFailedPrecondition) {
		t.Fatalf("an unexpectedly empty registered root must cause an inventory error: %v", err)
	}
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	preview, err := catalog.PreviewRemoveSeason(ctx, id, 1)
	if err != nil || len(preview.Paths) != 0 || preview.Token == "" {
		t.Fatalf("empty season preview = %+v, %v", preview, err)
	}
	if err := catalog.RemoveSeason(ctx, id, 1, ""); !errors.Is(err, ErrFailedPrecondition) {
		t.Fatalf("empty season did not require confirmation: %v", err)
	}
	outside := t.TempDir()
	protected := writeScanFile(t, outside, "Show - S01E01.mkv")
	seasonDir := filepath.Join(folder, "Season 01")
	if err := os.Symlink(outside, seasonDir); err != nil {
		t.Fatal(err)
	}
	if err := catalog.RemoveSeason(ctx, id, 1, preview.Token); err == nil {
		t.Fatal("season removal accepted a symlink in the title inventory")
	}
	checkSelectedSeasons(t, pool, id, 1)
	if _, err := os.Stat(protected); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(seasonDir); err != nil {
		t.Fatal(err)
	}
	if err := catalog.RemoveSeason(ctx, id, 1, preview.Token); err != nil {
		t.Fatal(err)
	}
	checkSelectedSeasons(t, pool, id)
	if _, err := catalog.PreviewRemoveSeason(ctx, id, 1); !errors.Is(err, ErrFailedPrecondition) {
		t.Fatalf("unselected season preview: %v", err)
	}
}

func TestRemoveSeasonPreservesVideoAndLinksWhenUnlinkFails(t *testing.T) {
	ctx := t.Context()
	pool := newPool(t)
	profile := insertProfile(t, pool, "series", "Series")
	catalog := New(NewStore(pool), Dependencies{Prober: probeFunc(goodScanProbe)})
	root := scanRootForTest(t, catalog, MediaSeries)
	id := insertSeries(t, pool, profile, 1, filepath.Join(root.Path, "Show"))
	exec(t, pool, `INSERT INTO seasons VALUES ($1,1,true), ($1,2,true)`, id)
	addRefreshEpisode(t, pool, id, 1, 1, 101, nil)
	video := writeScanFile(t, root.Path, "Show/Show - S01E01.mkv")
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	fileID := scanEpisodeFile(t, pool, 101)
	if fileID == nil {
		t.Fatal("scan did not link the video")
	}
	addRefreshEpisode(t, pool, id, 2, 1, 201, fileID)
	preview, err := catalog.PreviewRemoveSeason(ctx, id, 1)
	if err != nil || !slices.Equal(preview.Paths, []string{video}) {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	err = catalog.removeSeason(ctx, id, 1, preview.Token, func(*os.Root, string) error { return syscall.EACCES })
	if !errors.Is(err, syscall.EACCES) {
		t.Fatalf("video unlink failure: %v", err)
	}
	checkSelectedSeasons(t, pool, id, 2)
	if _, err := os.Stat(video); err != nil {
		t.Fatalf("failed unlink removed the video: %v", err)
	}
	for _, episode := range []int32{101, 201} {
		if linked := scanEpisodeFile(t, pool, episode); linked == nil || *linked != *fileID {
			t.Errorf("episode %d lost its link to video %d", episode, *fileID)
		}
	}
}
