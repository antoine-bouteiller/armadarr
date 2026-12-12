package library

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tmdb"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tvdb"
)

var refreshClock = time.Date(2026, 7, 12, 9, 0, 0, 0, time.UTC)

func refreshCatalog(pool *pgxpool.Pool, tmdbURL, tvdbURL string) *Library {
	return New(NewStore(pool), Dependencies{Metadata: NewTMDBMetadata(tmdb.New(tmdbURL, "token")), Episodes: NewTVDBEpisodeSource(tvdb.New(tvdbURL, "key", "")), Now: func() time.Time { return refreshClock }})
}

func startRefreshManager(t *testing.T, pool *pgxpool.Pool, catalog *Library) (*tasks.Manager, *tasks.Handle, *tasks.Store) {
	t.Helper()
	store := tasks.NewStore(pool)
	manager := tasks.NewManager(store)
	handle := manager.Register(tasks.Job{Name: refreshTaskName, Schedule: refreshSchedule, Run: catalog.refresh})
	catalog.refreshJob = handle
	// Seed a recent run so the worker runs only when the test requests one.
	exec(t, pool, `INSERT INTO task_runs (name,started_at,finished_at,failures) VALUES ('library.refresh',now(),now(),0)`)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- manager.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return manager, handle, store
}

func requestRefresh(t *testing.T, manager *tasks.Manager, handle *tasks.Handle) {
	t.Helper()
	previous, err := handle.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !manager.Request("library.refresh") {
		t.Fatal("refresh job not registered")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		status, err := handle.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if status.State == tasks.Idle && status.FinishedAt.After(previous.FinishedAt) {
			if status.Failure != nil {
				t.Fatalf("refresh job failed: %+v", status.Failure)
			}
			return
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("refresh did not finish")
		}
	}
}

func TestScheduledRefreshUsesEligibilityAndManualRefreshBypassesIt(t *testing.T) {
	pool := newPool(t)
	profile := insertProfile(t, pool, "movie", "Movie")
	var settled int32
	for _, movie := range []struct {
		id      int32
		hours   int
		release any
	}{
		{101, 2, "2026-10-01"},
		{102, 960, "2001-01-01"},
		{103, 48, "2026-07-02"},
		{104, 48, "2020-01-01"},
		{105, 48, nil},
		{110, 2, "2020-01-01"},
		{111, 2, "2020-01-01"},
	} {
		id := insertMovie(t, pool, profile, movie.id, fmt.Sprintf("/movies/%d", movie.id))
		exec(t, pool, `UPDATE movies SET refreshed_at=$1,digital_release_on=$2,original_language='hi' WHERE id=$3`, refreshClock.Add(-time.Duration(movie.hours)*time.Hour), movie.release, id)
		switch movie.id {
		case 110:
		case 111:
			exec(t, pool, `INSERT INTO movie_overviews VALUES ($1, 'en', '')`, id)
		default:
			exec(t, pool, `INSERT INTO movie_overviews VALUES ($1, 'en', ''), ($1, 'fr', '')`, id)
		}
		if movie.id == 104 {
			settled = id
		}
	}
	seriesProfile := insertProfile(t, pool, "series", "Series")
	for _, series := range []struct {
		id     int32
		status string
		last   string
	}{
		{106, "continuing", "2015-01-01"},
		{107, "ended", "2026-07-02"},
		{108, "ended", "2015-01-01"},
		{109, "ended", "2026-08-01"},
	} {
		id := insertSeries(t, pool, seriesProfile, series.id, fmt.Sprintf("/series/%d", series.id))
		exec(t, pool, `UPDATE series SET refreshed_at=$1,status=$2 WHERE id=$3`, refreshClock.Add(-48*time.Hour), series.status, id)
		exec(t, pool, `INSERT INTO series_overviews VALUES ($1, 'en', ''), ($1, 'fr', '')`, id)
		exec(t, pool, `INSERT INTO seasons VALUES ($1,1,true)`, id)
		exec(t, pool, `INSERT INTO episodes (series_id,season_number,episode_number,tvdb_id,title,overview,aired_at) VALUES ($1,1,1,$2,'Episode','',$3)`, id, series.id, series.last)
		if series.id == 107 {
			exec(t, pool, `INSERT INTO episodes (series_id,season_number,episode_number,tvdb_id,title,overview,aired_at) VALUES ($1,1,2,207,'Future episode','','2026-08-01')`, id)
		}
	}
	var mu sync.Mutex
	var calls []string
	tmdbURL := metadataServer(t, func(r *http.Request) string {
		mu.Lock()
		calls = append(calls, r.URL.Path)
		mu.Unlock()
		if strings.HasPrefix(r.URL.Path, "/movie/") {
			return `{"title":"Film","original_language":"ja","vote_average":6.5,"vote_count":40}`
		}
		return `{"name":"Show","original_language":"en","status":"Returning Series"}`
	})
	tvdbURL := metadataServer(t, func(r *http.Request) string {
		switch {
		case r.URL.Path == "/login":
			return `{"data":{"token":"test"}}`
		case strings.HasSuffix(r.URL.Path, "/extended"):
			return `{"data":{"seasons":[{"number":1,"type":{"type":"official"}}]}}`
		default:
			return `{"data":{"episodes":[]},"links":{"next":null}}`
		}
	})
	catalog := refreshCatalog(pool, tmdbURL, tvdbURL)
	manager, handle, _ := startRefreshManager(t, pool, catalog)
	requestRefresh(t, manager, handle)
	mu.Lock()
	got := slices.Clone(calls)
	mu.Unlock()
	slices.Sort(got)
	if want := []string{"/movie/102", "/movie/103", "/movie/105", "/movie/110", "/movie/111", "/tv/106", "/tv/107"}; !slices.Equal(got, want) {
		t.Fatalf("scheduled calls = %v, want %v", got, want)
	}
	var backfilled int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM movie_overviews o JOIN movies m ON m.id = o.movie_id WHERE m.tmdb_id IN (110, 111)`).Scan(&backfilled); err != nil || backfilled != 4 {
		t.Fatalf("backfilled %d overview rows, %v", backfilled, err)
	}
	var original string
	var rating float32
	var votes int32
	if err := pool.QueryRow(t.Context(), `SELECT original_language::text, tmdb_rating, tmdb_votes FROM movies WHERE tmdb_id=102`).Scan(&original, &rating, &votes); err != nil || original != "ja" || rating != 6.5 || votes != 40 {
		t.Fatalf("refreshed original_language = %s, rating %v, votes %d, %v", original, rating, votes, err)
	}
	if err := catalog.RefreshTitle(t.Context(), MediaMovie, settled); err != nil {
		t.Fatal(err)
	}
	var last time.Time
	if err := pool.QueryRow(t.Context(), `SELECT refreshed_at FROM movies WHERE id=$1`, settled).Scan(&last); err != nil || !last.Equal(refreshClock) {
		t.Fatalf("manual refreshed_at = %v, %v", last, err)
	}
}

func TestRefreshPreservesEpisodeIDsAndFilesAcrossMovesAndSwaps(t *testing.T) {
	pool := newPool(t)
	seriesProfile := insertProfile(t, pool, "series", "Series")
	seriesID := insertSeries(t, pool, seriesProfile, 40, "/series/Show")
	exec(t, pool, `UPDATE series SET series_type='daily' WHERE id=$1`, seriesID)
	exec(t, pool, `INSERT INTO seasons VALUES ($1,1,true),($1,3,true)`, seriesID)
	fileID := attachRefreshFile(t, pool, seriesID)
	id104 := addRefreshEpisode(t, pool, seriesID, 1, 4, 104, &fileID)
	id103 := addRefreshEpisode(t, pool, seriesID, 1, 3, 103, &fileID)
	addRefreshEpisode(t, pool, seriesID, 1, 2, 102, nil)
	// Negative numbers are permitted by the existing schema. The temporary reservation must avoid them.
	id999 := addRefreshEpisode(t, pool, seriesID, 1, -1, 999, &fileID)
	id106 := addRefreshEpisode(t, pool, seriesID, 3, math.MaxInt32, 106, nil)
	id107 := addRefreshEpisode(t, pool, seriesID, 3, math.MaxInt32-1, 107, nil)
	var response atomic.Int32
	tmdbURL := metadataServer(t, func(r *http.Request) string {
		if r.URL.Path == "/tv/40" {
			return `{"name":"Renamed Show","status":"Canceled","original_language":"hi","external_ids":{"tvdb_id":999}}`
		}
		return ""
	})
	tvdbURL := metadataServer(t, func(r *http.Request) string {
		switch r.URL.Path {
		case "/login":
			return `{"data":{"token":"test"}}`
		case "/series/40/extended":
			return `{"data":{"seasons":[{"number":0,"type":{"type":"official"}},{"number":3,"type":{"type":"official"}},{"number":4,"type":{"type":"official"}}],"genres":[{"slug":"anime"}]}}`
		case "/series/40/episodes/official/eng":
			if response.Load() == 0 {
				return `{"data":{"episodes":[{"id":104,"seasonNumber":2,"number":1},{"id":105,"seasonNumber":1,"number":4},
					{"id":106,"seasonNumber":3,"number":2147483647},{"id":107,"seasonNumber":3,"number":2147483646}]}}`
			}
			return `{"data":{"episodes":[{"id":105,"seasonNumber":2,"number":1},{"id":104,"seasonNumber":1,"number":4},
				{"id":107,"seasonNumber":3,"number":2147483647},{"id":106,"seasonNumber":3,"number":2147483646}]}}`
		default:
			return ""
		}
	})
	catalog := refreshCatalog(pool, tmdbURL, tvdbURL)
	if err := catalog.RefreshTitle(t.Context(), MediaSeries, seriesID); err != nil {
		t.Fatal(err)
	}
	checkRefreshEpisode(t, pool, 104, id104, 2, 1, &fileID)
	checkRefreshEpisode(t, pool, 103, id103, 1, 3, &fileID)
	var id105 int32
	var count int
	if err := pool.QueryRow(t.Context(), `SELECT id FROM episodes WHERE tvdb_id=105`).Scan(&id105); err != nil {
		t.Fatal(err)
	}
	checkRefreshEpisode(t, pool, 105, id105, 1, 4, nil)
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM episodes WHERE tvdb_id=102`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("dropped unlinked episodes remaining = %d, %v", count, err)
	}
	response.Store(1)
	if err := catalog.RefreshTitle(t.Context(), MediaSeries, seriesID); err != nil {
		t.Fatal(err)
	}
	checkRefreshEpisode(t, pool, 104, id104, 1, 4, &fileID)
	checkRefreshEpisode(t, pool, 105, id105, 2, 1, nil)
	checkRefreshEpisode(t, pool, 999, id999, 1, -1, &fileID)
	checkRefreshEpisode(t, pool, 106, id106, 3, math.MaxInt32-1, nil)
	checkRefreshEpisode(t, pool, 107, id107, 3, math.MaxInt32, nil)
	var selected []int32
	var all []int32
	var kind, status, title string
	if err := pool.QueryRow(t.Context(), `SELECT title,series_type::text,status::text,
  ARRAY(SELECT season_number FROM seasons WHERE series_id=$1 AND selected ORDER BY season_number),
  ARRAY(SELECT season_number FROM seasons WHERE series_id=$1 ORDER BY season_number) FROM series WHERE id=$1`, seriesID).Scan(&title, &kind, &status, &selected, &all); err != nil || title != "Renamed Show" || status != "ended" || kind != "daily" || !slices.Equal(selected, []int32{1, 3, 4}) || !slices.Equal(all, []int32{0, 1, 2, 3, 4}) {
		t.Fatalf("title %q type %q status %q selected %v all %v, err %v", title, kind, status, selected, all, err)
	}
}

func TestRefreshConflictLeavesSeriesIntactAndJobReconcilesItsIssue(t *testing.T) {
	pool := newPool(t)
	seriesProfile := insertProfile(t, pool, "series", "Series")
	seriesID := insertSeries(t, pool, seriesProfile, 40, "/series/Show")
	otherID := insertSeries(t, pool, seriesProfile, 41, "/series/Other")
	movieProfile := insertProfile(t, pool, "movie", "Movie")
	movieID := insertMovie(t, pool, movieProfile, 85, "/movies/Film")
	old := refreshClock.Add(-35 * 24 * time.Hour)
	exec(t, pool, `UPDATE series SET refreshed_at=$1`, old)
	exec(t, pool, `UPDATE movies SET refreshed_at=$1`, old)
	exec(t, pool, `INSERT INTO seasons VALUES ($1,1,true)`, seriesID)
	fileID := attachRefreshFile(t, pool, seriesID)
	id104 := addRefreshEpisode(t, pool, seriesID, 1, 4, 104, &fileID)
	var restoreSeries, restoreMovie atomic.Bool
	tmdbURL := metadataServer(t, func(r *http.Request) string {
		if strings.HasPrefix(r.URL.Path, "/tv/") {
			return `{"name":"Renamed","original_language":"ja","status":"Returning Series"}`
		}
		if restoreMovie.Load() && r.URL.Path == "/movie/85" {
			return `{"title":"Recovered","original_language":"ja"}`
		}
		return ""
	})
	tvdbURL := metadataServer(t, func(r *http.Request) string {
		switch r.URL.Path {
		case "/login":
			return `{"data":{"token":"test"}}`
		case "/series/40/extended", "/series/41/extended":
			return `{"data":{"seasons":[{"number":1,"type":{"type":"official"}}]}}`
		case "/series/40/episodes/official/eng":
			if restoreSeries.Load() {
				return `{"data":{"episodes":[{"id":104,"seasonNumber":1,"number":4},{"id":205,"seasonNumber":1,"number":5}]}}`
			}
			return `{"data":{"episodes":[{"id":205,"seasonNumber":1,"number":4}]}}`
		case "/series/41/episodes/official/eng":
			return `{"data":{"episodes":[]}}`
		default:
			return ""
		}
	})
	catalog := refreshCatalog(pool, tmdbURL, tvdbURL)
	manager, handle, taskStore := startRefreshManager(t, pool, catalog)
	requestRefresh(t, manager, handle)
	checkIssues := func(wantConflict bool) {
		t.Helper()
		issues, err := taskStore.ListIssues(t.Context(), false)
		if err != nil {
			t.Fatal(err)
		}
		foundConflict, foundMovie := false, false
		for _, issue := range issues {
			switch issue.Scope {
			case fmt.Sprintf("series/%d", seriesID):
				foundConflict = issue.Source == "library.refresh" && issue.Subject == "S01E04" && issue.Reason == "episode_number_conflict" && issue.Params["retainedId"] == "104" && issue.Params["incomingId"] == "205"
			case fmt.Sprintf("movie/%d", movieID):
				foundMovie = issue.Source == "library.refresh" && issue.Subject == "tmdb" && issue.Reason == "tmdb_not_found"
			}
		}
		wantCount := 1
		if wantConflict {
			wantCount++
		}
		if len(issues) != wantCount || foundConflict != wantConflict || !foundMovie {
			t.Fatalf("stored issues: %+v", issues)
		}
	}
	checkIssues(true)
	var oldTitle string
	var seriesTime, otherTime, movieTime time.Time
	if err := pool.QueryRow(t.Context(), `SELECT title,refreshed_at,(SELECT refreshed_at FROM series WHERE id=$2), (SELECT refreshed_at FROM movies WHERE id=$3) FROM series WHERE id=$1`, seriesID, otherID, movieID).Scan(&oldTitle, &seriesTime, &otherTime, &movieTime); err != nil || oldTitle != "Show" || !seriesTime.Equal(old) || !movieTime.Equal(old) || !otherTime.Equal(refreshClock) {
		t.Fatalf("title %q series %v other series %v movie %v, err %v", oldTitle, seriesTime, otherTime, movieTime, err)
	}
	checkRefreshEpisode(t, pool, 104, id104, 1, 4, &fileID)
	var count int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM episodes WHERE series_id=$1`, seriesID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("episode count = %d, %v", count, err)
	}
	var conflict *EpisodeNumberConflict
	if err := catalog.RefreshTitle(t.Context(), MediaSeries, seriesID); !errors.As(err, &conflict) || conflict.RetainedTVDBID != 104 || conflict.IncomingTVDBID != 205 {
		t.Fatalf("manual conflict = %v", err)
	}
	restoreSeries.Store(true)
	requestRefresh(t, manager, handle)
	checkIssues(false)
	checkRefreshEpisode(t, pool, 104, id104, 1, 4, &fileID)
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM episodes WHERE series_id=$1 AND tvdb_id=205 AND episode_number=5`, seriesID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("recovered episode count = %d, %v", count, err)
	}
	restoreMovie.Store(true)
	if err := catalog.RefreshTitle(t.Context(), MediaMovie, movieID); err != nil {
		t.Fatal(err)
	}
	if issues, err := taskStore.ListIssues(t.Context(), false); err != nil || len(issues) != 0 {
		t.Fatalf("issues after successful manual refresh: %+v, %v", issues, err)
	}
}

func attachRefreshFile(t *testing.T, pool *pgxpool.Pool, seriesID int32) int32 {
	t.Helper()
	var id int32
	if err := pool.QueryRow(t.Context(), `INSERT INTO media_files (series_id,path,size_bytes,modified_at,quality,quality_revision,added_at) VALUES ($1,'/series/Show/Show - S01E04.mkv',1,now(),'Unknown',1,now()) RETURNING id`, seriesID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func addRefreshEpisode(t *testing.T, pool *pgxpool.Pool, seriesID, season, number, tvdbID int32, fileID *int32) int32 {
	t.Helper()
	var id int32
	if err := pool.QueryRow(t.Context(), `INSERT INTO episodes (series_id,season_number,episode_number,tvdb_id,title,overview,media_file_id) VALUES ($1,$2,$3,$4,'Episode','',$5) RETURNING id`, seriesID, season, number, tvdbID, fileID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func checkRefreshEpisode(t *testing.T, pool *pgxpool.Pool, tvdbID, id, season, number int32, fileID *int32) {
	t.Helper()
	var gotID, gotSeason, gotNumber int32
	var gotFile *int32
	err := pool.QueryRow(t.Context(), `SELECT id,season_number,episode_number,media_file_id FROM episodes WHERE tvdb_id=$1`, tvdbID).Scan(&gotID, &gotSeason, &gotNumber, &gotFile)
	if err != nil || gotID != id || gotSeason != season || gotNumber != number || (fileID == nil && gotFile != nil) || (fileID != nil && (gotFile == nil || *gotFile != *fileID)) {
		t.Fatalf("episode %d: got row %d at S%02dE%02d file %v err %v; want row %d at S%02dE%02d file %v", tvdbID, gotID, gotSeason, gotNumber, gotFile, err, id, season, number, fileID)
	}
}

func TestRefreshLeavesNewSeasonsUnselectedWhenLatestKnownWasUnselected(t *testing.T) {
	pool := newPool(t)
	profile := insertProfile(t, pool, "series", "Series")
	id := insertSeries(t, pool, profile, 42, "/series/Show")
	exec(t, pool, `INSERT INTO seasons VALUES ($1,1,true),($1,2,false)`, id)
	tmdbURL := metadataServer(t, func(r *http.Request) string {
		if r.URL.Path == "/tv/42" {
			return `{"name":"Show","original_language":"en"}`
		}
		return ""
	})
	tvdbURL := metadataServer(t, func(r *http.Request) string {
		switch r.URL.Path {
		case "/login":
			return `{"data":{"token":"test"}}`
		case "/series/42/extended":
			return `{"data":{"seasons":[{"number":1,"type":{"type":"official"}},{"number":2,"type":{"type":"official"}},{"number":3,"type":{"type":"official"}}]}}`
		case "/series/42/episodes/official/eng":
			return `{"data":{"episodes":[]}}`
		default:
			return ""
		}
	})
	catalog := refreshCatalog(pool, tmdbURL, tvdbURL)
	if err := catalog.RefreshTitle(t.Context(), MediaSeries, id); err != nil {
		t.Fatal(err)
	}
	var selected, all []int32
	if err := pool.QueryRow(t.Context(), `SELECT array_agg(season_number ORDER BY season_number) FILTER (WHERE selected), array_agg(season_number ORDER BY season_number) FROM seasons WHERE series_id=$1`, id).Scan(&selected, &all); err != nil || !slices.Equal(selected, []int32{1}) || !slices.Equal(all, []int32{1, 2, 3}) {
		t.Fatalf("selected %v among %v, %v", selected, all, err)
	}
}

func TestScheduledRefreshClassifiesProviderFailuresWithoutChangingTitles(t *testing.T) {
	pool := newPool(t)
	profile := insertProfile(t, pool, "series", "Series")
	type issueKey struct{ subject, reason string }
	expected := map[string]issueKey{}
	for _, entry := range []struct {
		tmdbID int32
		issue  issueKey
	}{
		{40, issueKey{"tmdb", "unsupported_language"}},
		{41, issueKey{"tvdb", "tvdb_not_found"}},
		{42, issueKey{"tvdb", "metadata_unavailable"}},
	} {
		id := insertSeries(t, pool, profile, entry.tmdbID, fmt.Sprintf("/series/%d", entry.tmdbID))
		expected[fmt.Sprintf("series/%d", id)] = entry.issue
	}
	tmdbURL := metadataServer(t, func(r *http.Request) string {
		if r.URL.Path == "/tv/40" {
			return `{"name":"Should not be saved","original_language":"xx"}`
		}
		return `{"name":"Should not be saved","original_language":"en"}`
	})
	tvdbURL := metadataServer(t, func(r *http.Request) string {
		switch r.URL.Path {
		case "/login":
			return `{"data":{"token":"test"}}`
		case "/series/42/extended":
			return `{"data":{"seasons":[{"number":1,"type":{"type":"official"}}]}}`
		case "/series/42/episodes/official/eng":
			return `{"status":"failure"}`
		default:
			return ""
		}
	})
	catalog := refreshCatalog(pool, tmdbURL, tvdbURL)
	manager, handle, taskStore := startRefreshManager(t, pool, catalog)
	requestRefresh(t, manager, handle)
	issues, err := taskStore.ListIssues(t.Context(), false)
	if err != nil || len(issues) != len(expected) {
		t.Fatalf("stored issues: %+v, %v", issues, err)
	}
	for _, issue := range issues {
		if issue.Source != "library.refresh" || (issueKey{issue.Subject, string(issue.Reason)}) != expected[issue.Scope] {
			t.Errorf("unexpected issue: %+v", issue)
		}
	}
	var unchanged int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM series WHERE title='Show' AND refreshed_at IS NULL`).Scan(&unchanged); err != nil || unchanged != len(expected) {
		t.Fatalf("unchanged titles = %d, %v", unchanged, err)
	}
}
