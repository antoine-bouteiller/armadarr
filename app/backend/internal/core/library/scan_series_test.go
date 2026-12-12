package library

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tmdb"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tvdb"
)

func TestScanSeriesMatchesAiredEpisodesSelectsRegularSeasonsAndLimitsDepth(t *testing.T) {
	pool := newPool(t)
	insertProfile(t, pool, "series", "Series")
	tmdbURL := metadataServer(t, func(r *http.Request) string {
		switch r.URL.Path {
		case "/tv/600":
			return `{"name":"Show","status":"Returning Series","original_language":"en","external_ids":{"tvdb_id":500},"number_of_episodes":1}`
		case "/tv/601":
			return `{"name":"Unlinked Show","status":"Ended","original_language":"en"}`
		default:
			return ""
		}
	})
	tvdbURL := metadataServer(t, func(r *http.Request) string {
		switch r.URL.Path {
		case "/login":
			return `{"data":{"token":"token"}}`
		case "/series/500/extended":
			return `{"data":{"seasons":[{"number":0,"type":{"type":"official"}},{"number":1,"type":{"type":"official"}}]}}`
		case "/series/500/episodes/official/eng":
			return `{"data":{"episodes":[{"id":100,"seasonNumber":0,"number":1},{"id":101,"seasonNumber":1,"number":1,"aired":"2026-01-05"},{"id":102,"seasonNumber":1,"number":2},{"id":103,"seasonNumber":1,"number":3}]},"links":{"next":null}}`
		default:
			return ""
		}
	})
	store := tasks.NewStore(pool)
	var probePaths []string
	catalog := New(NewStore(pool), Dependencies{
		Metadata: NewTMDBMetadata(tmdb.New(tmdbURL, "token")), Episodes: NewTVDBEpisodeSource(tvdb.New(tvdbURL, "key", "")), TaskStore: store,
		Prober: probeFunc(func(ctx context.Context, path string) (ffprobe.Snapshot, error) {
			probePaths = append(probePaths, path)
			return goodScanProbe(ctx, path)
		}),
	})
	root := scanRootForTest(t, catalog, MediaSeries)
	const folder = "Show {tmdb-600}/"
	special := writeScanFile(t, root.Path, folder+"Season 00/Show - S00E01.mkv")
	multi := writeScanFile(t, root.Path, folder+"Season 01/Show - S01E02E03.mkv")
	for _, name := range []string{
		"Season 01/Show - S09E01.mkv", "Featurettes/Making Of.mkv", "Season 01/Disc 1/Show - S01E01.mkv",
		"Season 01/Show - S01E02E03.de.srt", "Season 01/Show - S01E01.en.srt",
	} {
		writeScanFile(t, root.Path, folder+name)
	}
	if err := os.Mkdir(filepath.Join(root.Path, "Unlinked Show {tmdb-601}"), 0o700); err != nil {
		t.Fatal(err)
	}
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	if !slices.Equal(probePaths, []string{special, multi}) {
		t.Fatalf("probed videos = %v, want only linked videos %s and %s", probePaths, special, multi)
	}
	if first, second := scanEpisodeFile(t, pool, 102), scanEpisodeFile(t, pool, 103); first == nil || second == nil || *first != *second {
		t.Fatalf("multi-episode files differ: %v %v", first, second)
	}
	if scanEpisodeFile(t, pool, 100) == nil || scanEpisodeFile(t, pool, 101) != nil {
		t.Fatal("inventory failed to attach special or exceeded the depth limit")
	}
	series := scanTitleID(t, pool, MediaSeries, 600)
	var selected []int32
	var aired time.Time
	if err := pool.QueryRow(t.Context(), `SELECT ARRAY(SELECT season_number FROM seasons WHERE series_id=$1 AND selected ORDER BY season_number),
		(SELECT aired_at FROM episodes WHERE tvdb_id=101)`, series).Scan(&selected, &aired); err != nil || !slices.Equal(selected, []int32{1}) || !aired.Equal(time.Date(2026, 1, 6, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("selected seasons %v, aired time %v, err %v", selected, aired, err)
	}
	var sidecars int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM subtitle_files s JOIN episodes e ON e.media_file_id=s.media_file_id
		WHERE e.tvdb_id=102 AND s.language='de' AND s.origin='external'`).Scan(&sidecars); err != nil || sidecars != 1 {
		t.Fatalf("multi-episode sidecar = %d, %v", sidecars, err)
	}
	checkScanIssues(t, store, root, map[string]string{
		folder + "Season 01/Show - S09E01.mkv": "unmatched_file", folder + "Season 01/Show - S01E01.en.srt": "unexpected_file", "Unlinked Show {tmdb-601}": "no_tvdb_id",
	})
	// Discovery from existing files only selects seasons when a title is first catalogued.
	exec(t, pool, `UPDATE seasons SET selected=false WHERE series_id=$1 AND season_number=1`, series)
	requestScan(t, manager, catalog.scanJob)
	if err := pool.QueryRow(t.Context(), `SELECT ARRAY(SELECT season_number FROM seasons WHERE series_id=$1 AND selected)`, series).Scan(&selected); err != nil || len(selected) != 0 {
		t.Fatalf("rescan changed selection: %v, %v", selected, err)
	}
}

func TestIncompleteSeriesReadPreservesLinksDismissalsAndRemovalIssues(t *testing.T) {
	pool := newPool(t)
	profile := insertProfile(t, pool, "series", "Series")
	store := tasks.NewStore(pool)
	reporter := store.Reporter("library.remove_season")
	catalog := New(NewStore(pool), Dependencies{Prober: probeFunc(goodScanProbe), TaskStore: store, RemoveSeasonReporter: reporter})
	root := scanRootForTest(t, catalog, MediaSeries)
	series := insertSeries(t, pool, profile, 500, filepath.Join(root.Path, "Show"))
	exec(t, pool, `INSERT INTO seasons VALUES ($1,1,true)`, series)
	addRefreshEpisode(t, pool, series, 1, 1, 101, nil)
	writeScanFile(t, root.Path, "Show/Season 01/Show - S01E01.mkv")
	writeScanFile(t, root.Path, "Show/Season 01/Show - S01E01.fr.srt")
	unmatched := writeScanFile(t, root.Path, "Show/Season 01/Show - S01E99.mkv")
	orphan := writeScanFile(t, root.Path, "Show/Season 01/Show - S01E99.en.srt")
	absent := filepath.Join(root.Path, "Show", "Season 01", "Show - S01E02.en.srt")
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	file := scanEpisodeFile(t, pool, 101)
	if file == nil {
		t.Fatal("fixture episode did not get a file")
	}
	issue := scanIssueForSubject(t, store, "library.scan", unmatched)
	if err := store.DismissIssue(t.Context(), issue.ID); err != nil {
		t.Fatal(err)
	}
	if err := reporter.Reconcile(t.Context(), fmt.Sprintf("series/%d", series), []tasks.Issue{
		{Subject: orphan, Reason: "season_delete_failed"},
		{Subject: absent, Reason: "season_delete_failed"},
	}); err != nil {
		t.Fatal(err)
	}
	season := filepath.Dir(unmatched)
	if err := os.Chmod(season, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(season, 0o700) }) //nolint:gosec // restore search access on the temporary directory
	requestScan(t, manager, catalog.scanJob)
	checkScanIssues(t, store, root, map[string]string{"Show": "folder_unreadable", "Show/Season 01/Show - S01E99.mkv": "unmatched_file", "Show/Season 01/Show - S01E99.en.srt": "unexpected_file"})
	if current := scanIssueForSubject(t, store, "library.scan", unmatched); current.ID != issue.ID || current.DismissedAt == nil {
		t.Fatalf("incomplete read changed dismissal: %+v", current)
	}
	if current := scanEpisodeFile(t, pool, 101); current == nil || *current != *file {
		t.Fatalf("incomplete read changed episode file from %v to %v", file, current)
	}
	var sidecars int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM subtitle_files WHERE media_file_id=$1`, *file).Scan(&sidecars); err != nil || sidecars != 1 {
		t.Fatalf("incomplete read changed sidecars: %d, %v", sidecars, err)
	}
	scanIssueForSubject(t, store, "library.remove_season", absent)
	if err := os.Chmod(season, 0o700); err != nil { //nolint:gosec // restore search access on the temporary directory
		t.Fatal(err)
	}
	requestScan(t, manager, catalog.scanJob)
	checkScanIssues(t, store, root, map[string]string{"Show/Season 01/Show - S01E99.mkv": "unmatched_file", "Show/Season 01/Show - S01E99.en.srt": "unexpected_file"})
	if got := scanRemovalSubjects(t, store); !slices.Equal(got, []string{orphan}) {
		t.Fatalf("after restoring access: removal issues = %v, want remaining subtitle only", got)
	}
	if err := os.Remove(orphan); err != nil {
		t.Fatal(err)
	}
	requestScan(t, manager, catalog.scanJob)
	checkScanIssues(t, store, root, map[string]string{"Show/Season 01/Show - S01E99.mkv": "unmatched_file"})
	if got := scanRemovalSubjects(t, store); len(got) != 0 {
		t.Fatalf("after removing subtitle: removal issues = %v", got)
	}
}

func TestScanPreservesUnchangedEpisodeClaimsBeforeMatchingNewFiles(t *testing.T) {
	pool := newPool(t)
	profile := insertProfile(t, pool, "series", "Series")
	store := tasks.NewStore(pool)
	catalog := New(NewStore(pool), Dependencies{Prober: probeFunc(goodScanProbe), TaskStore: store})
	root := scanRootForTest(t, catalog, MediaSeries)
	series := insertSeries(t, pool, profile, 500, filepath.Join(root.Path, "Show"))
	exec(t, pool, `INSERT INTO seasons VALUES ($1,1,true)`, series)
	addRefreshEpisode(t, pool, series, 1, 1, 101, nil)
	addRefreshEpisode(t, pool, series, 1, 2, 102, nil)
	first := writeScanFile(t, root.Path, "Show/Show - S01E01-A.mkv")
	writeScanFile(t, root.Path, "Show/Show - S01E01-B.mkv")
	writeScanFile(t, root.Path, "Show/Show - S01E01E02.mkv")
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	firstID, path := scanEpisodeAttachedPath(t, pool, 101)
	if path != first || scanEpisodeFile(t, pool, 102) != nil {
		t.Fatalf("unexpected initial claims: episode 1 at %q or partial multi-file claim on episode 2", path)
	}
	checkScanIssues(t, store, root, map[string]string{"Show/Show - S01E01-B.mkv": "ambiguous", "Show/Show - S01E01E02.mkv": "ambiguous"})
	issues, err := store.ListIssues(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range issues {
		if issue.Reason == "ambiguous" && issue.Params["kind"] != "series" {
			t.Fatalf("ambiguous issue did not identify a series: %+v", issue)
		}
	}
	earlier := writeScanFile(t, root.Path, "Show/Show - S01E01-0.mkv")
	requestScan(t, manager, catalog.scanJob)
	if current, path := scanEpisodeAttachedPath(t, pool, 101); current != firstID || path != first {
		t.Fatalf("earlier new file displaced a matching row: %d at %q", current, path)
	}
	checkScanIssues(t, store, root, map[string]string{"Show/Show - S01E01-0.mkv": "ambiguous", "Show/Show - S01E01-B.mkv": "ambiguous", "Show/Show - S01E01E02.mkv": "ambiguous"})
	if err := os.Remove(first); err != nil {
		t.Fatal(err)
	}
	requestScan(t, manager, catalog.scanJob)
	if current, path := scanEpisodeAttachedPath(t, pool, 101); current == firstID || path != earlier {
		t.Fatalf("new claim after removing first video: %d at %q", current, path)
	}
	checkScanIssues(t, store, root, map[string]string{"Show/Show - S01E01-B.mkv": "ambiguous", "Show/Show - S01E01E02.mkv": "ambiguous"})
}

func TestScanResolvesFolderIDAliasesForRootKindAndKeepsTVDBToken(t *testing.T) {
	pool := newPool(t)
	insertProfile(t, pool, "movie", "Movies")
	insertProfile(t, pool, "series", "Series")
	tmdbURL := metadataServer(t, func(r *http.Request) string {
		switch r.URL.Path {
		case "/find/500":
			if r.URL.Query().Get("external_source") == "tvdb_id" {
				return `{"tv_results":[{"id":501}]}`
			}
		case "/find/tt700":
			if r.URL.Query().Get("external_source") == "imdb_id" {
				return `{"tv_results":[{"id":700}]}`
			}
		case "/find/tt900":
			return `{"movie_results":[{"id":900}]}`
		case "/find/800":
			return `{"tv_results":[{"id":801},{"id":802}]}`
		case "/find/901":
			return `{"tv_results":[{"id":901}]}`
		case "/tv/501":
			return `{"name":"A","original_language":"en","external_ids":{"tvdb_id":501}}`
		case "/tv/600":
			return `{"name":"B","original_language":"en","external_ids":{"tvdb_id":602}}`
		case "/tv/700":
			return `{"name":"C","original_language":"en","external_ids":{"tvdb_id":701}}`
		case "/movie/900":
			return `{"title":"E","original_language":"en"}`
		default:
			t.Errorf("unexpected TMDB call: %s", r.URL)
		}
		return ""
	})
	tvdbURL := metadataServer(t, func(r *http.Request) string {
		switch r.URL.Path {
		case "/login":
			return `{"data":{"token":"token"}}`
		case "/series/500/extended", "/series/602/extended", "/series/701/extended":
			return `{"data":{"seasons":[{"number":1,"type":{"type":"official"}}]}}`
		case "/series/500/episodes/official/eng", "/series/602/episodes/official/eng", "/series/701/episodes/official/eng":
			return `{"data":{"episodes":[]},"links":{"next":null}}`
		default:
			t.Errorf("unexpected TVDB call: %s", r.URL)
			return ""
		}
	})
	store := tasks.NewStore(pool)
	catalog := New(NewStore(pool), Dependencies{
		Metadata: NewTMDBMetadata(tmdb.New(tmdbURL, "token")), Episodes: NewTVDBEpisodeSource(tvdb.New(tvdbURL, "key", "")),
		TaskStore: store, Prober: probeFunc(goodScanProbe),
	})
	seriesRoot := scanRootForTest(t, catalog, MediaSeries)
	movieRoot := scanRootForTest(t, catalog, MediaMovie)
	for _, fixture := range []struct {
		root    RootFolder
		folders []string
	}{
		{seriesRoot, []string{"A [tvdbid-500]", "B [tmdbid-600]", "C [imdbid-tt700]", "D {tvdb-800}", "Two IDs {tmdb-600} [tvdb-800]"}},
		{movieRoot, []string{"E {imdb-tt900}", "F {tvdb-901}", "Wrong delimiter [tmdb-777}"}},
	} {
		for _, folder := range fixture.folders {
			if err := os.Mkdir(filepath.Join(fixture.root.Path, folder), 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	var ids []int32
	if err := pool.QueryRow(t.Context(), `SELECT ARRAY(SELECT tvdb_id FROM series ORDER BY tmdb_id)`).Scan(&ids); err != nil || !slices.Equal(ids, []int32{500, 602, 701}) {
		t.Fatalf("series TVDB IDs = %v, %v", ids, err)
	}
	if err := pool.QueryRow(t.Context(), `SELECT ARRAY(SELECT tmdb_id FROM movies ORDER BY tmdb_id)`).Scan(&ids); err != nil || !slices.Equal(ids, []int32{900}) {
		t.Fatalf("movie TMDB IDs = %v, %v", ids, err)
	}
	checkScanIssues(t, store, seriesRoot, map[string]string{"D {tvdb-800}": "unmatched_folder", "Two IDs {tmdb-600} [tvdb-800]": "unmatched_folder"})
	checkScanIssues(t, store, movieRoot, map[string]string{"F {tvdb-901}": "unmatched_folder", "Wrong delimiter [tmdb-777}": "unmatched_folder"})
}

func TestRescanKeepsUnchangedFileOnEpisodeMovedByRefresh(t *testing.T) {
	pool := newPool(t)
	insertProfile(t, pool, "series", "Series")
	metadata := &scanSeriesMetadata{}
	episodes := &scanEpisodeSource{data: []EpisodeMetadata{{TVDBID: 104, SeasonNumber: 1, Number: 4}}}
	catalog := New(NewStore(pool), Dependencies{Metadata: metadata, Episodes: episodes, Prober: probeFunc(goodScanProbe)})
	root := scanRootForTest(t, catalog, MediaSeries)
	video := writeScanFile(t, root.Path, "Show {tmdb-400}/Season 01/Show - S01E04.mkv")
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	series := scanTitleID(t, pool, MediaSeries, 400)
	fileID, path := scanEpisodeAttachedPath(t, pool, 104)
	if path != video {
		t.Fatalf("fixture episode lost its video: %q", path)
	}
	var episodeID int32
	if err := pool.QueryRow(t.Context(), `SELECT id FROM episodes WHERE tvdb_id=104`).Scan(&episodeID); err != nil {
		t.Fatal(err)
	}
	episodes.data = []EpisodeMetadata{{TVDBID: 104, SeasonNumber: 2, Number: 1}, {TVDBID: 105, SeasonNumber: 1, Number: 4}}
	if err := catalog.RefreshTitle(t.Context(), MediaSeries, series); err != nil {
		t.Fatal(err)
	}
	requestScan(t, manager, catalog.scanJob)
	checkRefreshEpisode(t, pool, 104, episodeID, 2, 1, &fileID)
	if scanEpisodeFile(t, pool, 105) != nil || metadata.calls != 2 {
		t.Fatalf("rescan relinked the filename to episode 105 or refreshed metadata (%d calls)", metadata.calls)
	}
}

type scanSeriesMetadata struct {
	Metadata
	calls int
}

func (m *scanSeriesMetadata) Series(context.Context, int, string) (SeriesMetadata, error) {
	m.calls++
	return SeriesMetadata{TitleMetadata: TitleMetadata{Title: "Show", OriginalLanguage: "en"}, TVDBID: 500, Status: SeriesContinuing}, nil
}

type scanEpisodeSource struct{ data []EpisodeMetadata }

func (*scanEpisodeSource) Series(context.Context, int) (TVDBSeries, error) {
	return TVDBSeries{Seasons: []int{1, 2}}, nil
}

func (s *scanEpisodeSource) Episodes(context.Context, int, string) ([]EpisodeMetadata, error) {
	return s.data, nil
}

func scanEpisodeFile(t *testing.T, pool *pgxpool.Pool, tvdbID int32) *int32 {
	t.Helper()
	var id *int32
	if err := pool.QueryRow(t.Context(), `SELECT media_file_id FROM episodes WHERE tvdb_id=$1`, tvdbID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func scanEpisodeAttachedPath(t *testing.T, pool *pgxpool.Pool, tvdbID int32) (int32, string) {
	t.Helper()
	var id int32
	var path string
	if err := pool.QueryRow(t.Context(), `SELECT f.id,f.path FROM episodes e JOIN media_files f ON f.id=e.media_file_id WHERE e.tvdb_id=$1`, tvdbID).Scan(&id, &path); err != nil {
		t.Fatal(err)
	}
	return id, path
}

func scanRemovalSubjects(t *testing.T, store *tasks.Store) []string {
	t.Helper()
	issues, err := store.ListIssues(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	var subjects []string
	for _, issue := range issues {
		if issue.Source == "library.remove_season" && strings.HasPrefix(issue.Scope, "series/") {
			subjects = append(subjects, issue.Subject)
		}
	}
	return subjects
}

func TestScanAddsResolvedTitleWithoutPartialInventory(t *testing.T) {
	pool := newPool(t)
	insertProfile(t, pool, "series", "Series")
	metadata := &scanSeriesMetadata{}
	episodes := &scanEpisodeSource{data: []EpisodeMetadata{{TVDBID: 101, SeasonNumber: 1, Number: 1}}}
	store := tasks.NewStore(pool)
	catalog := New(NewStore(pool), Dependencies{Metadata: metadata, Episodes: episodes, TaskStore: store, Prober: probeFunc(goodScanProbe)})
	root := scanRootForTest(t, catalog, MediaSeries)
	const folder = "Show {tmdb-400}"
	writeScanFile(t, root.Path, folder+"/A Show - S01E01.mkv")
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root.Path, folder, "Season 01")); err != nil {
		t.Fatal(err)
	}
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	scanTitleID(t, pool, MediaSeries, 400)
	if file := scanEpisodeFile(t, pool, 101); file != nil {
		t.Fatal("scan attached a file from only a partially readable title")
	}
	checkScanIssues(t, store, root, map[string]string{folder: "folder_unreadable"})
}
