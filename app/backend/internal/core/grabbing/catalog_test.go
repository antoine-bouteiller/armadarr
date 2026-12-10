package grabbing

import (
	"slices"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func TestLoadsCatalogForSearchAndCoverage(t *testing.T) {
	ctx := t.Context()
	pool, err := database.Open(ctx, dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	now := time.Date(2026, 7, 11, 21, 0, 0, 0, time.FixedZone("UTC-04", -4*3600))
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`
		INSERT INTO quality_profiles (media_kind, name, upgrade_allowed, items, cutoff, min_format_score, cutoff_format_score, min_upgrade_format_score, trash_id)
		VALUES ('movie', 'Movies', true, '[]', '', 0, 0, 0, 'movie'), ('series', 'Series', true, '[]', '', 0, 0, 0, 'series');
		INSERT INTO movies (tmdb_id, imdb_id, title, clean_title, year, overview, runtime_minutes, original_language, metadata_language, path, minimum_availability, digital_release_on, quality_profile_id, added_at)
		VALUES (101, 'tt1234567', 'King Kong', 'kingkong', 2005, '', 187, 'en', 'fr', '/movies/King Kong', 'released', '2026-07-12', 1, now()),
		       (102, NULL, 'Upcoming', 'upcoming', 2026, '', NULL, 'ja', 'en', '/movies/Upcoming', 'released', '2026-07-13', 1, now()),
		       (103, NULL, 'Owned', 'owned', 2026, '', NULL, 'en', 'en', '/movies/Owned', 'announced', NULL, 1, now());
		INSERT INTO movie_alternate_titles (movie_id, clean_title, title) VALUES (1, 'leroikong', 'Le Roi Kong');
		INSERT INTO series (tmdb_id, tvdb_id, imdb_id, title, clean_title, year, overview, runtime_minutes, original_language, original_language_override, metadata_language, status, series_type, path, season_folder, quality_profile_id, added_at)
		VALUES (201, 301, 'tt7654321', 'Show', 'show', 2020, '', 45, 'ja', 'ko', 'en', 'continuing', 'standard', '/series/Show', true, 2, now());
		INSERT INTO series_alternate_titles (series_id, clean_title, title) VALUES (1, 'anothershow', 'Another Show');
		INSERT INTO seasons (series_id, season_number, selected) VALUES (1, 1, true), (1, 2, true), (1, 3, false);
		INSERT INTO media_files (movie_id, series_id, path, size_bytes, modified_at, quality, quality_revision, scene_name, added_at)
		VALUES (3, NULL, '/movies/Owned/Owned.mkv', 250, now(), 'Bluray-1080p', 1, 'Owned.2026', now()),
		       (NULL, 1, '/series/Show/S01E01.mkv', 100, now(), 'WEBDL-1080p', 2, 'Show.S01E01.PROPER', now());
	`)
	exec(`
		INSERT INTO episodes (series_id, season_number, episode_number, absolute_number, tvdb_id, title, overview, aired_at, runtime_minutes, media_file_id)
		VALUES (1, 1, 1, 1, 401, 'One', '', $1, 41, 2),
		       (1, 1, 2, 2, 402, 'Two', '', $1, NULL, NULL),
		       (1, 3, 1, 3, 403, 'Three', '', $2, 42, 2),
		       (1, 3, 2, 4, 404, 'Four', '', NULL, NULL, NULL);
	`, now, now.Add(time.Second))

	catalog, err := LoadCatalog(ctx, pool, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Movies()) != 3 || len(catalog.Series()) != 1 {
		t.Fatalf("catalog counts: movies=%d series=%d", len(catalog.Movies()), len(catalog.Series()))
	}
	movie := catalog.Match("Le.Roi.Kong.2005.1080p.BluRay.x264-GRP", library.MediaMovie).Movie
	if movie == nil || movie.ID != 1 || movie.TMDBID != 101 || movie.IMDbID == nil || *movie.IMDbID != "tt1234567" || movie.OriginalLanguage != "en" ||
		movie.QualityProfileID != 1 || movie.Year == nil || *movie.Year != 2005 || !movie.Available || !movie.Missing || movie.File != nil {
		t.Fatalf("movie snapshot = %+v", movie)
	}
	if upcoming := catalog.Movie(2); upcoming == nil || upcoming.Available || upcoming.Missing {
		t.Fatalf("upcoming movie = %+v", upcoming)
	}
	if owned := catalog.Movie(3); owned == nil || !owned.Available || owned.Missing || !owned.HasFile || owned.File == nil || owned.File.ID != 1 {
		t.Fatalf("owned movie = %+v", owned)
	}

	show := catalog.SeriesByID(1)
	if show == nil || show.TMDBID != 201 || show.TVDBID != 301 || show.Year == nil || *show.Year != 2020 || show.IMDbID == nil || *show.IMDbID != "tt7654321" ||
		show.OriginalLanguage != "ko" || show.TMDBOriginalLanguage != "ja" || show.OriginalLanguageOverride != "ko" ||
		show.QualityProfileID != 2 || show.RuntimeMinutes == nil || *show.RuntimeMinutes != 45 || show.Availability != library.Partial ||
		!slices.Equal(show.AlternateTitles, []string{"Another Show"}) || len(show.Seasons) != 3 || show.Seasons[1].Availability != library.Upcoming {
		t.Fatalf("series snapshot = %+v", show)
	}
	got := catalog.Match("Another.Show.S01+S03.1080p.BluRay.x264-GRP", library.MediaSeries)
	if got.Status != MatchUnique || len(got.Episodes) != 4 {
		t.Fatalf("pack match = %+v", got)
	}
	first, missing, future, undated := got.Episodes[0], got.Episodes[1], got.Episodes[2], got.Episodes[3]
	if first.RuntimeMinutes == nil || *first.RuntimeMinutes != 41 || first.AbsoluteNumber == nil || *first.AbsoluteNumber != 1 ||
		first.File == nil || first.File.ID != 2 || first.File.SceneName == nil || *first.File.SceneName != "Show.S01E01.PROPER" ||
		first.File.SizeBytes != 100 || first.File.Quality != "WEBDL-1080p" || first.File.QualityRevision != 2 || !first.Selected || first.Missing ||
		first.AiredAt == nil || !first.AiredAt.Equal(now) || !missing.Missing || missing.File != nil || missing.RuntimeMinutes != nil ||
		future.Selected || future.Missing || future.AiredAt == nil || !future.AiredAt.Equal(now.Add(time.Second)) || future.File == nil || future.File.ID != 2 ||
		undated.AiredAt != nil || undated.Missing {
		t.Fatalf("pack lost catalog facts: %+v", got.Episodes)
	}
	if episode := catalog.Episode(missing.ID); episode == nil || episode.SeriesID != show.ID || episode.SeasonNumber != 1 || !episode.Missing {
		t.Fatalf("episode target = %+v", episode)
	}
}
