package library_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

func TestCatalogMigrationEnforcesFileOwnershipAndCascades(t *testing.T) {
	pool := newPool(t)
	profile := insertProfile(t, pool, "movie", "Movie")
	seriesProfile := insertProfile(t, pool, "series", "Series")
	movie := insertMovie(t, pool, profile, 7, "/movies/Film")
	series := insertSeries(t, pool, seriesProfile, 8, "/series/Show")
	insertFile := `INSERT INTO media_files (movie_id, series_id, path, size_bytes, modified_at, quality, quality_revision, added_at)
		VALUES ($1, $2, $3, 10, now(), 'Unknown', $4, now()) RETURNING id`
	var file int32
	checkState(t, pool.QueryRow(t.Context(), insertFile, nil, nil, "/orphan", 1).Scan(&file), "23514")
	checkState(t, pool.QueryRow(t.Context(), insertFile, movie, series, "/both", 1).Scan(&file), "23514")
	checkState(t, pool.QueryRow(t.Context(), insertFile, movie, nil, "/bad-revision", 0).Scan(&file), "23514")
	if err := pool.QueryRow(t.Context(), insertFile, movie, nil, "/first", 1).Scan(&file); err != nil {
		t.Fatal(err)
	}
	var unused int32
	checkState(t, pool.QueryRow(t.Context(), insertFile, movie, nil, "/second", 1).Scan(&unused), "23505")

	exec(t, pool, `INSERT INTO subtitle_files (media_file_id, path, language, forced, hearing_impaired, origin, size_bytes, modified_at, added_at)
		VALUES ($1, '/first.en.srt', 'en', false, false, 'external', 5, now(), now())`, file)
	exec(t, pool, `INSERT INTO transcode_scans VALUES ($1, 1, 'en', now())`, file)
	exec(t, pool, `DELETE FROM movies WHERE id = $1`, movie)
	for _, table := range []string{"media_files", "subtitle_files", "transcode_scans"} {
		var count int
		if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM "+table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("%s rows after deleting movie = %d, err = %v", table, count, err)
		}
	}
}

func TestRegisterRootRejectsInvalidAndOverlappingPaths(t *testing.T) {
	catalog := library.New(library.NewStore(newPool(t)))
	base := t.TempDir()
	root := filepath.Join(base, "movies")
	child := filepath.Join(root, "child")
	readOnly := filepath.Join(base, "read-only")
	alias := filepath.Join(base, "alias")
	for _, dir := range []string{root, child, readOnly} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(readOnly, 0o500); err != nil { //nolint:gosec // keep the fixture searchable but unwritable
		t.Fatal(err)
	}
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(base, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := catalog.AddRootFolder(t.Context(), library.MediaMovie, root); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		path string
		want error
	}{
		{"relative", "movies", library.ErrInvalidArgument},
		{"missing", filepath.Join(base, "missing"), library.ErrInvalidArgument},
		{"file", file, library.ErrInvalidArgument},
		{"unwritable", readOnly, library.ErrInvalidArgument},
		{"duplicate", root, library.ErrAlreadyExists},
		{"inside", child, library.ErrInvalidArgument},
		{"around", base, library.ErrInvalidArgument},
		{"symlink duplicate", alias, library.ErrAlreadyExists},
		{"symlink inside", filepath.Join(alias, "child"), library.ErrInvalidArgument},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := catalog.AddRootFolder(t.Context(), library.MediaSeries, tc.path); !errors.Is(err, tc.want) {
				t.Fatalf("add root %q: got %v, want %v", tc.path, err, tc.want)
			}
		})
	}
}

func TestListRootsCountsDirectTitlesOfItsKind(t *testing.T) {
	pool := newPool(t)
	catalog := library.New(library.NewStore(pool))
	movieDir := t.TempDir()
	moviePath, err := filepath.EvalSymlinks(movieDir)
	if err != nil {
		t.Fatal(err)
	}
	movieRoot, err := catalog.AddRootFolder(t.Context(), library.MediaMovie, movieDir)
	if err != nil {
		t.Fatal(err)
	}
	seriesDir := t.TempDir()
	seriesPath, err := filepath.EvalSymlinks(seriesDir)
	if err != nil {
		t.Fatal(err)
	}
	seriesRoot, err := catalog.AddRootFolder(t.Context(), library.MediaSeries, seriesDir)
	if err != nil {
		t.Fatal(err)
	}
	movieProfile := insertProfile(t, pool, "movie", "Movie")
	seriesProfile := insertProfile(t, pool, "series", "Series")
	insertMovie(t, pool, movieProfile, 1, filepath.Join(moviePath, "A"))
	insertMovie(t, pool, movieProfile, 2, filepath.Join(moviePath, "B", "Nested"))
	insertMovie(t, pool, movieProfile, 3, filepath.Join(seriesPath, "Wrong kind"))
	insertSeries(t, pool, seriesProfile, 4, filepath.Join(seriesPath, "C"))
	insertSeries(t, pool, seriesProfile, 5, filepath.Join(seriesPath, "D"))
	insertSeries(t, pool, seriesProfile, 6, filepath.Join(moviePath, "Wrong kind"))

	// Titles do not need to be on disk to remain catalogued or count toward a root.
	roots, err := catalog.ListRootFolders(t.Context())
	if err != nil || len(roots) != 2 {
		t.Fatalf("list roots = %+v, %v", roots, err)
	}
	want := map[int32]library.RootFolder{
		movieRoot.ID:  {ID: movieRoot.ID, Kind: library.MediaMovie, Path: moviePath, TitleCount: 1},
		seriesRoot.ID: {ID: seriesRoot.ID, Kind: library.MediaSeries, Path: seriesPath, TitleCount: 2},
	}
	for _, root := range roots {
		if root.ID <= 0 || root != want[root.ID] {
			t.Fatalf("root = %+v, want %+v", root, want[root.ID])
		}
		delete(want, root.ID)
	}
}

func TestAddDefaultsFallsBackToFirstProfileOfEachKind(t *testing.T) {
	pool := newPool(t)
	catalog := library.New(library.NewStore(pool))
	insertProfile(t, pool, "movie", "Zulu")
	series := insertProfile(t, pool, "series", "Aardvark")
	movie := insertProfile(t, pool, "movie", "Alpha")
	insertProfile(t, pool, "series", "Beta")

	got, err := catalog.GetAddDefaults(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got.Movie != (library.MovieDefaults{QualityProfileID: movie, MinimumAvailability: library.AvailabilityReleased}) ||
		got.Series.RootFolderID != 0 || got.Series.QualityProfileID != series || got.Series.SeasonFolder == nil || !*got.Series.SeasonFolder {
		t.Fatalf("effective unset defaults = %+v", got)
	}
}

func TestAddDefaultsPersistsChoicesAndIgnoresDanglingReferences(t *testing.T) {
	pool := newPool(t)
	catalog := library.New(library.NewStore(pool))
	fallback := insertProfile(t, pool, "movie", "Alpha")
	profile := insertProfile(t, pool, "movie", "Zulu")
	seriesProfile := insertProfile(t, pool, "series", "Series")
	movieRoot, err := catalog.AddRootFolder(t.Context(), library.MediaMovie, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	seriesRoot, err := catalog.AddRootFolder(t.Context(), library.MediaSeries, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	seasonFolder := false
	want := library.AddDefaults{
		Movie:  library.MovieDefaults{RootFolderID: movieRoot.ID, QualityProfileID: profile, MinimumAvailability: library.AvailabilityInCinemas},
		Series: library.SeriesDefaults{RootFolderID: seriesRoot.ID, QualityProfileID: seriesProfile, SeasonFolder: &seasonFolder},
	}
	if err := catalog.UpdateAddDefaults(t.Context(), want); err != nil {
		t.Fatal(err)
	}
	catalog = library.New(library.NewStore(pool))
	check := func(want library.AddDefaults) {
		t.Helper()
		got, err := catalog.GetAddDefaults(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if got.Movie != want.Movie || got.Series.RootFolderID != want.Series.RootFolderID ||
			got.Series.QualityProfileID != want.Series.QualityProfileID || got.Series.SeasonFolder == nil || *got.Series.SeasonFolder != *want.Series.SeasonFolder {
			t.Fatalf("effective defaults = %+v after storing %+v", got, want)
		}
	}
	check(want)

	exec(t, pool, `DELETE FROM root_folders WHERE id = $1`, movieRoot.ID)
	exec(t, pool, `DELETE FROM quality_profiles WHERE id = $1`, profile)
	want.Movie.RootFolderID = 0
	want.Movie.QualityProfileID = fallback
	check(want)

	exec(t, pool, `DELETE FROM quality_profiles WHERE id = $1`, fallback)
	want.Movie.QualityProfileID = 0
	check(want)
}

func checkState(t *testing.T, err error, state string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != state {
		t.Fatalf("got %v, want PostgreSQL error %s", err, state)
	}
}

func exec(t *testing.T, pool *pgxpool.Pool, query string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func insertProfile(t *testing.T, pool *pgxpool.Pool, kind, name string) int32 {
	t.Helper()
	var id int32
	if err := pool.QueryRow(t.Context(), `INSERT INTO quality_profiles
		(media_kind, name, upgrade_allowed, items, cutoff, min_format_score, cutoff_format_score, min_upgrade_format_score, trash_id)
		VALUES ($1, $2, false, '[]', '', 0, 0, 0, $2) RETURNING id`, kind, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func insertMovie(t *testing.T, pool *pgxpool.Pool, profile, tmdb int32, path string) int32 {
	t.Helper()
	var id int32
	if err := pool.QueryRow(t.Context(), `INSERT INTO movies
		(tmdb_id, title, clean_title, overview, original_language, path, minimum_availability, quality_profile_id, added_at)
		VALUES ($1, 'Film', 'film', '', 'en', $2, 'released', $3, now()) RETURNING id`, tmdb, path, profile).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func insertSeries(t *testing.T, pool *pgxpool.Pool, profile, tmdb int32, path string) int32 {
	t.Helper()
	var id int32
	if err := pool.QueryRow(t.Context(), `INSERT INTO series
		(tmdb_id, tvdb_id, title, clean_title, overview, original_language, status, series_type, path, season_folder, quality_profile_id, added_at)
		VALUES ($1, $1, 'Show', 'show', '', 'en', 'continuing', 'standard', $2, true, $3, now()) RETURNING id`, tmdb, path, profile).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
