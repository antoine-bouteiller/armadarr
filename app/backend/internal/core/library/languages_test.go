package library

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func TestNativeTMDBDoesNotSubstituteForeignForUnsupportedNative(t *testing.T) {
	languages := Languages{Native: "", Foreign: "en"}
	if got := languages.NativeTMDB(); got != "" {
		t.Fatalf("native TMDB locale = %q, want no override", got)
	}
}

func TestLanguagesSettingValidatesCodesAndRequestsRefreshOnlyOnChange(t *testing.T) {
	pool := newPool(t)
	catalog := refreshCatalog(pool, "", "")
	_, handle, _ := startRefreshManager(t, pool, catalog)
	ctx := t.Context()

	if got, err := catalog.Languages(ctx); err != nil || got != (Languages{Native: "en", Foreign: "en"}) {
		t.Fatalf("default languages = %+v, %v", got, err)
	}
	if err := catalog.UpdateLanguages(ctx, Languages{Native: "sv", Foreign: "en"}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("unsupported native language: %v", err)
	}
	if got, _ := catalog.Languages(ctx); got != (Languages{Native: "en", Foreign: "en"}) {
		t.Fatalf("rejected update stored %+v", got)
	}

	previous := refreshStatus(t, handle)
	french := Languages{Native: "fr", Foreign: "en"}
	if err := catalog.UpdateLanguages(ctx, french); err != nil {
		t.Fatal(err)
	}
	waitForRefreshAfter(t, handle, previous.FinishedAt)
	if got, err := catalog.Languages(ctx); err != nil || got != french {
		t.Fatalf("stored languages = %+v, %v", got, err)
	}

	previous = refreshStatus(t, handle)
	if err := catalog.UpdateLanguages(ctx, french); err != nil {
		t.Fatal(err)
	}
	if status := refreshStatus(t, handle); status.State != tasks.Idle || !status.FinishedAt.Equal(previous.FinishedAt) {
		t.Fatalf("saving the same languages requested a refresh: %+v", status)
	}
}

func TestTitlesAreDescribedInTheirMetadataLanguage(t *testing.T) {
	pool := newPool(t)
	ctx := t.Context()
	var mu sync.Mutex
	var tmdbCalls []string
	tmdbURL := metadataServer(t, func(r *http.Request) string {
		language := r.URL.Query().Get("language")
		mu.Lock()
		tmdbCalls = append(tmdbCalls, r.URL.Path+" "+language)
		mu.Unlock()
		movieTranslations := `"translations":{"translations":[{"iso_639_1":"fr","data":{"title":""}},{"iso_639_1":"en","data":{"title":"The Intouchables"}}]}`
		seriesTranslations := `"translations":{"translations":[{"iso_639_1":"fr","iso_3166_1":"FR","data":{"name":"","overview":"Ancien résumé"}},{"iso_639_1":"en","iso_3166_1":"GB","data":{"name":"Call My Agent!","overview":"English series overview"}}]}`
		switch r.URL.Path + " " + language {
		case "/movie/77338 en-US":
			return `{"title":"The Intouchables","original_language":"fr","release_date":"2011-11-02","overview":"English overview",` + movieTranslations + `}`
		case "/movie/77338 fr-FR":
			return `{"title":"Intouchables","original_language":"fr","release_date":"2011-11-02","overview":"Résumé français",` + movieTranslations + `}`
		case "/movie/949 en-US":
			return `{"title":"Heat","original_language":"en","release_date":"1995-12-15"}`
		case "/tv/67398 en-US":
			return `{"name":"Call My Agent!","original_language":"fr","external_ids":{"tvdb_id":300},` + seriesTranslations + `}`
		case "/tv/67398 fr-FR":
			return `{"name":"Dix pour cent","original_language":"fr","overview":"Résumé de la série","external_ids":{"tvdb_id":300},` + seriesTranslations + `}`
		}
		return ""
	})
	var tvdbCalls []string
	tvdbURL := metadataServer(t, func(r *http.Request) string {
		mu.Lock()
		tvdbCalls = append(tvdbCalls, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/login":
			return `{"data":{"token":"t"}}`
		case "/series/300/extended":
			return `{"data":{"seasons":[{"number":1,"type":{"type":"official"}}]}}`
		case "/series/300/episodes/official/fra":
			return `{"data":{"episodes":[{"id":3001,"seasonNumber":1,"number":1,"name":"Cécile"}]},"links":{"next":null}}`
		}
		return ""
	})
	catalog := refreshCatalog(pool, tmdbURL, tvdbURL)
	_, handle, _ := startRefreshManager(t, pool, catalog)
	if err := catalog.UpdateLanguages(ctx, Languages{Native: "fr", Foreign: "en"}); err != nil {
		t.Fatal(err)
	}
	waitForRefreshAfter(t, handle, time.Time{})
	movieRoot, err := catalog.AddRootFolder(ctx, MediaMovie, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	seriesRoot, err := catalog.AddRootFolder(ctx, MediaSeries, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	movieProfile, seriesProfile := insertProfile(t, pool, "movie", "Movie"), insertProfile(t, pool, "series", "Series")
	takeCalls := func() []string {
		mu.Lock()
		defer mu.Unlock()
		calls := tmdbCalls
		tmdbCalls = nil
		return calls
	}

	intouchables, err := catalog.Add(ctx, AddRequest{Kind: MediaMovie, TMDBID: 77338, RootFolderID: movieRoot.ID, QualityProfileID: movieProfile})
	if err != nil {
		t.Fatal(err)
	}
	if calls := takeCalls(); !slices.Equal(calls, []string{"/movie/77338 en-US", "/movie/77338 fr-FR"}) {
		t.Fatalf("native movie calls = %q", calls)
	}
	checkTitleLanguage(t, pool, "movies", intouchables, "Intouchables", "fr", []string{"The Intouchables"})
	if _, err := os.Stat(filepath.Join(movieRoot.Path, "Intouchables (2011) {tmdb-77338}")); err != nil {
		t.Fatalf("native title folder: %v", err)
	}

	heat, err := catalog.Add(ctx, AddRequest{Kind: MediaMovie, TMDBID: 949, RootFolderID: movieRoot.ID, QualityProfileID: movieProfile})
	if err != nil {
		t.Fatal(err)
	}
	if calls := takeCalls(); !slices.Equal(calls, []string{"/movie/949 en-US"}) {
		t.Fatalf("foreign movie calls = %q", calls)
	}
	checkTitleLanguage(t, pool, "movies", heat, "Heat", "en", nil)

	show, err := catalog.Add(ctx, AddRequest{Kind: MediaSeries, TMDBID: 67398, RootFolderID: seriesRoot.ID, QualityProfileID: seriesProfile, Seasons: []int{1}})
	if err != nil {
		t.Fatal(err)
	}
	if calls := takeCalls(); !slices.Equal(calls, []string{"/tv/67398 en-US", "/tv/67398 fr-FR"}) {
		t.Fatalf("native series calls = %q", calls)
	}
	checkTitleLanguage(t, pool, "series", show, "Dix pour cent", "fr", []string{"Call My Agent!"})
	series, err := catalog.GetSeries(ctx, show)
	if err != nil || series.Overviews["fr"] != "Résumé de la série" || series.Overviews["en"] != "English series overview" {
		t.Fatalf("series overviews = %v, %v", series.Overviews, err)
	}
	var episode string
	if err := pool.QueryRow(ctx, `SELECT title FROM episodes WHERE tvdb_id = 3001`).Scan(&episode); err != nil || episode != "Cécile" {
		t.Fatalf("episode title = %q, %v (TVDB calls %q)", episode, err, tvdbCalls)
	}

	if err := catalog.RefreshTitle(ctx, MediaMovie, intouchables); err != nil {
		t.Fatal(err)
	}
	if calls := takeCalls(); !slices.Equal(calls, []string{"/movie/77338 fr-FR"}) {
		t.Fatalf("native movie refresh calls = %q", calls)
	}

	previous := refreshStatus(t, handle)
	if err := catalog.UpdateLanguages(ctx, Languages{Native: "en", Foreign: "en"}); err != nil {
		t.Fatal(err)
	}
	waitForRefreshAfter(t, handle, previous.FinishedAt)
	checkTitleLanguage(t, pool, "movies", intouchables, "The Intouchables", "en", nil)
	if calls := takeCalls(); slices.Contains(calls, "/movie/949 en-US") {
		t.Fatalf("refresh revisited a title whose language did not change: %q", calls)
	}
}

func checkTitleLanguage(t *testing.T, pool *pgxpool.Pool, table string, id int32, title, language string, alternates []string) {
	t.Helper()
	var gotTitle, gotLanguage string
	if err := pool.QueryRow(t.Context(), `SELECT title, metadata_language::text FROM `+table+` WHERE id = $1`, id).Scan(&gotTitle, &gotLanguage); err != nil {
		t.Fatal(err)
	}
	alternateTable, owner := "movie_alternate_titles", "movie_id"
	if table == "series" {
		alternateTable, owner = "series_alternate_titles", "series_id"
	}
	rows, err := pool.Query(t.Context(), `SELECT title FROM `+alternateTable+` WHERE `+owner+` = $1 ORDER BY title`, id)
	if err != nil {
		t.Fatal(err)
	}
	var gotAlternates []string
	for rows.Next() {
		var alternate string
		if err := rows.Scan(&alternate); err != nil {
			t.Fatal(err)
		}
		gotAlternates = append(gotAlternates, alternate)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if gotTitle != title || gotLanguage != language || !slices.Equal(gotAlternates, alternates) {
		t.Fatalf("%s %d = %q in %s with alternates %q, want %q in %s with %q", table, id, gotTitle, gotLanguage, gotAlternates, title, language, alternates)
	}
}

func refreshStatus(t *testing.T, handle *tasks.Handle) tasks.Status {
	t.Helper()
	status, err := handle.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return status
}

func waitForRefreshAfter(t *testing.T, handle *tasks.Handle, finished time.Time) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for {
		status, err := handle.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if status.State == tasks.Idle && status.FinishedAt.After(finished) {
			if status.Failure != nil {
				t.Fatalf("refresh failed: %+v", status.Failure)
			}
			return
		}
		select {
		case <-time.After(5 * time.Millisecond):
		case <-ctx.Done():
			t.Fatal("refresh did not finish")
		}
	}
}

func TestOriginalLanguageOverrideDrivesTitleLanguagesAndSurvivesRefresh(t *testing.T) {
	pool := newPool(t)
	ctx := t.Context()
	var mu sync.Mutex
	var calls []string
	tmdbLanguage := "fr"
	tmdbURL := metadataServer(t, func(r *http.Request) string {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, r.URL.Path+" "+r.URL.Query().Get("language"))
		if r.URL.Path != "/movie/974950" {
			return ""
		}
		return `{"title":"Emilia Pérez","original_language":"` + tmdbLanguage + `","release_date":"2024-08-21"}`
	})
	takeCalls := func() []string {
		mu.Lock()
		defer mu.Unlock()
		taken := calls
		calls = nil
		return taken
	}
	catalog := refreshCatalog(pool, tmdbURL, "")
	_, handle, _ := startRefreshManager(t, pool, catalog)
	if err := catalog.UpdateLanguages(ctx, Languages{Native: "fr", Foreign: "en"}); err != nil {
		t.Fatal(err)
	}
	waitForRefreshAfter(t, handle, time.Time{})
	root, err := catalog.AddRootFolder(ctx, MediaMovie, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	profile := insertProfile(t, pool, "movie", "Movie")
	id, err := catalog.Add(ctx, AddRequest{Kind: MediaMovie, TMDBID: 974950, RootFolderID: root.ID, QualityProfileID: profile})
	if err != nil {
		t.Fatal(err)
	}
	checkTitleLanguage(t, pool, "movies", id, "Emilia Pérez", "fr", nil)
	checkOriginal := func(effective, tmdb, override string) {
		t.Helper()
		movie, err := catalog.GetMovie(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if movie.OriginalLanguage != effective || movie.TMDBOriginalLanguage != tmdb || movie.OriginalLanguageOverride != override {
			t.Fatalf("original languages = %q, TMDB %q, override %q; want %q, %q, %q",
				movie.OriginalLanguage, movie.TMDBOriginalLanguage, movie.OriginalLanguageOverride, effective, tmdb, override)
		}
	}

	previous := refreshStatus(t, handle)
	takeCalls()
	if err := catalog.UpdateMovie(ctx, id, profile, AvailabilityReleased, "es"); err != nil {
		t.Fatal(err)
	}
	waitForRefreshAfter(t, handle, previous.FinishedAt)
	checkOriginal("es", "fr", "es")
	checkTitleLanguage(t, pool, "movies", id, "Emilia Pérez", "en", nil)
	if got := takeCalls(); !slices.Equal(got, []string{"/movie/974950 en-US"}) {
		t.Fatalf("refresh of the overridden movie asked TMDB %q", got)
	}

	video := writeScanFile(t, filepath.Join(root.Path, "Emilia Perez (2024) {tmdb-974950}"), "movie.mkv")
	stamp := time.Unix(1700000000, 0)
	if err := os.Chtimes(video, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO media_files(movie_id,path,size_bytes,modified_at,quality,quality_revision,added_at,media_info)
		VALUES($1,$2,7,$3,'Unknown',1,now(),'{"container":"matroska","tracks":[]}')`, id, video, stamp)
	candidates, err := catalog.TranscodeCandidates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || candidates[0].Original != "es" {
		t.Fatalf("transcode candidates = %+v", candidates)
	}

	mu.Lock()
	tmdbLanguage = "it"
	mu.Unlock()
	if err := catalog.RefreshTitle(ctx, MediaMovie, id); err != nil {
		t.Fatal(err)
	}
	checkOriginal("es", "it", "es")

	previous = refreshStatus(t, handle)
	if err := catalog.UpdateMovie(ctx, id, profile, AvailabilityReleased, "es"); err != nil {
		t.Fatal(err)
	}
	if status := refreshStatus(t, handle); status.State != tasks.Idle || !status.FinishedAt.Equal(previous.FinishedAt) {
		t.Fatalf("saving the same override requested a refresh: %+v", status)
	}
	if err := catalog.UpdateMovie(ctx, id, profile, AvailabilityReleased, "xx"); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("unknown override: %v", err)
	}
	checkOriginal("es", "it", "es")
	if err := catalog.UpdateMovie(ctx, id, profile, AvailabilityReleased, ""); err != nil {
		t.Fatal(err)
	}
	checkOriginal("it", "it", "")

	seriesProfile := insertProfile(t, pool, "series", "Series")
	show := insertSeries(t, pool, seriesProfile, 1, "/series/show")
	if err := catalog.UpdateSeries(ctx, show, seriesProfile, SeriesStandard, "es"); err != nil {
		t.Fatal(err)
	}
	series, err := catalog.GetSeries(ctx, show)
	if err != nil {
		t.Fatal(err)
	}
	if series.OriginalLanguage != "es" || series.OriginalLanguageOverride != "es" || series.TMDBOriginalLanguage == "es" {
		t.Fatalf("series original languages = %q, TMDB %q, override %q", series.OriginalLanguage, series.TMDBOriginalLanguage, series.OriginalLanguageOverride)
	}
	if err := catalog.UpdateSeries(ctx, show, seriesProfile, SeriesStandard, "xx"); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("unknown series override: %v", err)
	}
}
