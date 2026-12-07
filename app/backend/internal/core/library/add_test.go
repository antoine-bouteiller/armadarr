package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

type lifecycleMetadata struct {
	scanMetadata
	series map[int]SeriesMetadata
}

func (m *lifecycleMetadata) Series(_ context.Context, id int, _ string) (SeriesMetadata, error) {
	series, ok := m.series[id]
	if !ok {
		return SeriesMetadata{}, ErrMetadataNotFound
	}
	return series, nil
}

type lifecycleEpisodeSource struct {
	details  map[int]TVDBSeries
	episodes map[int][]EpisodeMetadata
}

func (s *lifecycleEpisodeSource) Series(_ context.Context, id int) (TVDBSeries, error) {
	return s.details[id], nil
}

func (s *lifecycleEpisodeSource) Episodes(_ context.Context, id int, _ string) ([]EpisodeMetadata, error) {
	return s.episodes[id], nil
}

func TestAddNamesFoldersAndSelectsOnlyRequestedSeasons(t *testing.T) {
	ctx := t.Context()
	pool := newPool(t)
	movies := insertProfile(t, pool, "movie", "Movies")
	series := insertProfile(t, pool, "series", "Series")
	mission := scanMovie("Mission: Impossible")
	mission.Year = 1996
	law := SeriesMetadata{TitleMetadata: TitleMetadata{Title: "Law & Order: Special Victims Unit (1999)", Year: 1999, OriginalLanguage: "en"}, TVDBID: 75692, Status: SeriesContinuing}
	metadata := &lifecycleMetadata{scanMetadata: scanMetadata{movies: map[int]MovieMetadata{
		954: mission,
		955: {TitleMetadata: TitleMetadata{Title: "L'Été, [Déjà] & Kiki's?", OriginalLanguage: "fr"}},
		956: {TitleMetadata: TitleMetadata{Title: ". .Film", OriginalLanguage: "en"}},
		957: {TitleMetadata: TitleMetadata{Title: "\u1112\u1161\u11ab\u1100\u1173\u11af", OriginalLanguage: "ko"}},
	}}, series: map[int]SeriesMetadata{1: law, 2: law}}
	catalog := New(NewStore(pool), Dependencies{Metadata: metadata, Episodes: &lifecycleEpisodeSource{details: map[int]TVDBSeries{75692: {Seasons: []int{1, 2}}}}})
	movieRoot := scanRootForTest(t, catalog, MediaMovie)
	seriesRoot := scanRootForTest(t, catalog, MediaSeries)

	movie, err := catalog.Add(ctx, AddRequest{Kind: MediaMovie, TMDBID: 954, RootFolderID: movieRoot.ID, QualityProfileID: movies})
	if err != nil {
		t.Fatal(err)
	}
	moviePath := filepath.Join(movieRoot.Path, "Mission Impossible (1996) {tmdb-954}")
	if info, err := os.Stat(moviePath); err != nil || !info.IsDir() {
		t.Fatalf("movie directory = %v, %v", info, err)
	}
	versions := scanRowVersions(t, pool)
	if again, err := catalog.Add(ctx, AddRequest{Kind: MediaMovie, TMDBID: 954}); err != nil || again != movie || scanRowVersions(t, pool) != versions || len(metadata.calls) != 1 {
		t.Fatalf("second movie add was not a no-op: %d, %v, calls %v", again, err, metadata.calls)
	}

	const folder = "Law and Order Special Victims Unit (1999) {tvdb-75692}"
	request := AddRequest{Kind: MediaSeries, TMDBID: 1, RootFolderID: seriesRoot.ID, QualityProfileID: series, Seasons: []int{1, 999}}
	if _, err := catalog.Add(ctx, request); !errors.Is(err, ErrNotFound) {
		t.Fatalf("invalid initial seasons: %v", err)
	}
	if rows, err := catalog.ListRootFolders(ctx); err != nil || len(rows) != 2 || rows[0].TitleCount+rows[1].TitleCount != 1 {
		t.Fatalf("invalid initial seasons inserted a title: %+v, %v", rows, err)
	}
	if _, err := os.Lstat(filepath.Join(seriesRoot.Path, folder)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid initial seasons created the series folder: %v", err)
	}
	marker := writeScanFile(t, seriesRoot.Path, folder+"/notes.txt")
	request.Seasons = []int{1}
	id, err := catalog.Add(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	var path string
	if err := pool.QueryRow(ctx, `SELECT path FROM series WHERE id=$1`, id).Scan(&path); err != nil || path != filepath.Join(seriesRoot.Path, folder) {
		t.Fatalf("series path = %q, %v", path, err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("did not adopt the existing directory: %v", err)
	}
	checkSelectedSeasons(t, pool, id, 1)
	if _, err := catalog.Add(ctx, AddRequest{Kind: MediaSeries, TMDBID: 1, Seasons: []int{2, 999}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("invalid existing seasons: %v", err)
	}
	checkSelectedSeasons(t, pool, id, 1)
	if again, err := catalog.Add(ctx, AddRequest{Kind: MediaSeries, TMDBID: 1, Seasons: []int{2}}); err != nil || again != id {
		t.Fatalf("add empty season ignored request: %d, %v", again, err)
	}
	checkSelectedSeasons(t, pool, id, 1, 2)
	request.TMDBID = 2
	if _, err := catalog.Add(ctx, request); !errors.Is(err, ErrTVDBIDInUse) {
		t.Fatalf("duplicate TVDB ID: %v", err)
	}
	for _, tc := range []struct {
		tmdbID int
		folder string
	}{
		{955, "L'Ete Deja and Kiki's {tmdb-955}"},
		{956, "Film {tmdb-956}"},
		{957, "한글 {tmdb-957}"},
	} {
		id, err := catalog.Add(ctx, AddRequest{Kind: MediaMovie, TMDBID: tc.tmdbID, RootFolderID: movieRoot.ID, QualityProfileID: movies})
		if err != nil {
			t.Fatal(err)
		}
		if title, err := catalog.GetMovie(ctx, id); err != nil || filepath.Base(title.Path) != tc.folder {
			t.Errorf("folder for movie %d: got %q, %v; want %q", tc.tmdbID, filepath.Base(title.Path), err, tc.folder)
		}
	}
}

func checkSelectedSeasons(t *testing.T, pool *pgxpool.Pool, id int32, want ...int32) {
	t.Helper()
	var got []int32
	if err := pool.QueryRow(t.Context(), `SELECT ARRAY(SELECT season_number FROM seasons WHERE series_id=$1 AND selected ORDER BY season_number)`, id).Scan(&got); err != nil || !slices.Equal(got, want) {
		t.Fatalf("selected seasons = %v, %v; want %v", got, err, want)
	}
}

func TestAddRefusesToCreateFolderInRootThatLooksUnmounted(t *testing.T) {
	ctx := t.Context()
	pool := newPool(t)
	profile := insertProfile(t, pool, "movie", "Movies")
	metadata := &scanMetadata{movies: map[int]MovieMetadata{2: scanMovie("New Film")}}
	catalog := New(NewStore(pool), Dependencies{Metadata: metadata})
	root := scanRootForTest(t, catalog, MediaMovie)
	insertMovie(t, pool, profile, 1, filepath.Join(root.Path, "Previously Present"))
	if id, err := catalog.Add(ctx, AddRequest{Kind: MediaMovie, TMDBID: 2, RootFolderID: root.ID, QualityProfileID: profile}); err == nil {
		t.Errorf("added title %d to an unexpectedly empty root", id)
	}
	if entries, err := os.ReadDir(root.Path); err != nil || len(entries) != 0 {
		t.Errorf("unavailable root was changed: %v, %v", entries, err)
	}
	if titles, err := catalog.ListMovies(ctx); err != nil || len(titles) != 1 || titles[0].TMDBID != 1 {
		t.Errorf("catalog changed while root was unavailable: %v, %v", titles, err)
	}
}
