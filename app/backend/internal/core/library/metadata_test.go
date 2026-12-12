package library

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tmdb"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tvdb"
)

func metadataServer(t *testing.T, responses func(*http.Request) string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body := responses(r); body != "" {
			fmt.Fprint(w, body)
		} else {
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func TestMetadataErrorPreservesOriginalProviderCause(t *testing.T) {
	cause := fmt.Errorf("TMDB /movie/17: %w", tmdb.ErrNotFound)
	err := providerError("tmdb", cause)
	var metadata *MetadataError
	if !errors.As(err, &metadata) || !errors.Is(err, ErrMetadataNotFound) || !errors.Is(metadata.Cause(), cause) || errors.Is(metadata.Cause(), ErrMetadataNotFound) {
		t.Fatalf("metadata error = %v; want catalog not-found with original cause %v", err, cause)
	}
	if direct := (&MetadataError{Provider: "tmdb", Err: cause}).Cause(); !errors.Is(direct, cause) {
		t.Fatalf("direct cause = %v, want %v", direct, cause)
	}
}

func TestMovieMetadataPersistsEarliestReleasesAndSupportsCatalogSearch(t *testing.T) {
	pool := newPool(t)
	tmdbURL := metadataServer(t, func(r *http.Request) string {
		switch r.URL.Path {
		case "/movie/17":
			return `{"id":17,"title":"A Great Film","original_language":"cn","release_date":"2026-04-01","runtime":115,"vote_average":7.84,"vote_count":1234,"overview":"Film overview","poster_path":"/film.jpg","external_ids":{"imdb_id":"tt17"},"alternative_titles":{"titles":[{"title":"Un Film"},{"title":"UN FILM"}]},"release_dates":{"results":[{"release_dates":[{"type":1,"release_date":"2025-12-15T00:00:00Z"},{"type":3,"release_date":"2026-04-12T00:00:00Z"},{"type":4,"release_date":"2026-05-12T00:00:00Z"}]},{"release_dates":[{"type":3,"release_date":"2026-04-01T00:00:00Z"},{"type":5,"release_date":"2026-06-01T00:00:00Z"},{"type":4,"release_date":"2026-05-04T00:00:00Z"}]}]}}`
		case "/movie/18":
			return `{"id":18,"original_language":"xx"}`
		case "/search/movie":
			return `{"results":[{"id":19,"title":"Another Film"},{"id":17,"title":"A Great Film","release_date":"2026-04-01","poster_path":"/film.jpg"}]}`
		default:
			return ""
		}
	})
	catalog := New(NewStore(pool), Dependencies{Metadata: NewTMDBMetadata(tmdb.New(tmdbURL, "token"))})
	ctx := t.Context()
	if _, err := catalog.prepareMovie(ctx, 18, "", false); !errors.Is(err, ErrUnsupportedLanguage) {
		t.Fatalf("unsupported language: %v", err)
	}
	movie, err := catalog.prepareMovie(ctx, 17, "", false)
	if err != nil {
		t.Fatal(err)
	}
	profile := insertProfile(t, pool, "movie", "Movie")
	now := time.Date(2026, 7, 12, 9, 0, 0, 0, time.UTC)
	id, err := catalog.store.insertMovie(ctx, movie, "/movies/a great film", MovieDefaults{QualityProfileID: profile, MinimumAvailability: AvailabilityReleased}, now)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		title, clean, language, imdb, overview, poster, cinemas, digital, physical string
		year, runtime, votes                                                       int32
		rating                                                                     float32
		added, refreshed                                                           time.Time
	}
	if err := pool.QueryRow(ctx, `SELECT title, clean_title, original_language::text, imdb_id, overview, poster_path,
  in_cinemas_on::text, digital_release_on::text, physical_release_on::text, year, runtime_minutes, tmdb_rating, tmdb_votes, added_at, refreshed_at
  FROM movies WHERE id = $1`, id).Scan(&got.title, &got.clean, &got.language, &got.imdb, &got.overview, &got.poster,
		&got.cinemas, &got.digital, &got.physical, &got.year, &got.runtime, &got.rating, &got.votes, &got.added, &got.refreshed); err != nil {
		t.Fatal(err)
	}
	if got.title != "A Great Film" || got.clean != "agreatfilm" || got.language != "zh" || got.imdb != "tt17" || got.overview != "Film overview" || got.poster != "/film.jpg" ||
		got.cinemas != "2026-04-01" || got.digital != "2026-05-04" || got.physical != "2026-06-01" || got.year != 2026 || got.runtime != 115 || got.rating != 7.84 || got.votes != 1234 || !got.added.Equal(now) || !got.refreshed.Equal(now) {
		t.Fatalf("stored movie: %+v", got)
	}
	var clean, alt string
	if err := pool.QueryRow(ctx, `SELECT clean_title, title FROM movie_alternate_titles WHERE movie_id=$1 AND (SELECT count(*) FROM movie_alternate_titles)=1`, id).Scan(&clean, &alt); err != nil || clean != "unfilm" || alt != "Un Film" {
		t.Fatalf("alternate title: %q %q %v", clean, alt, err)
	}
	results, err := catalog.SearchTitles(ctx, MediaMovie, "Film", 0)
	if err != nil || len(results) != 2 || results[0].TMDBID != 19 || results[0].LibraryID != 0 || results[1].LibraryID != id || results[1].Year != 2026 {
		t.Fatalf("search: %+v %v", results, err)
	}
}

func TestSeriesMetadataUsesOfficialSeasonsAndDetectsTypeOnInsert(t *testing.T) {
	tmdbURL := metadataServer(t, func(r *http.Request) string {
		if r.URL.Path == "/tv/25" {
			return `{"id":25,"name":"The Series","status":"Canceled","original_language":"hi","first_air_date":"2020-01-02","episode_run_time":[58],"vote_average":0,"vote_count":0,"external_ids":{"tvdb_id":18},"alternative_titles":{"results":[{"title":"Alternate Series"}]}}`
		}
		return ""
	})
	for _, tc := range []struct {
		name, seasons, genres, episodes string
		want                            []int32
		kind                            SeriesType
	}{
		{"anime", `[{"number":1,"type":{"type":"official"}},{"number":2,"type":{"type":"dvd"}}]`, `[{"slug":"drama"},{"slug":"anime"}]`, `[{"id":88,"seasonNumber":3,"number":1,"name":"Pilot","overview":"Pilot overview","aired":"2026-01-05","runtime":25}]`, []int32{1, 3}, SeriesAnime},
		{"daily", `[{"number":0,"type":{"type":"official"}},{"number":2023,"type":{"type":"official"}},{"number":2024,"type":{"type":"official"}}]`, `[]`, `[]`, []int32{0, 2023, 2024}, SeriesDaily},
		{"standard", `[{"number":1,"type":{"type":"official"}},{"number":2,"type":{"type":"official"}}]`, `[{"slug":"drama"}]`, `[]`, []int32{1, 2}, SeriesStandard},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool := newPool(t)
			profile := insertProfile(t, pool, "series", "Series")
			// Supply the folder's TVDB ID even though the TMDB record links a different series.
			tvdbURL := metadataServer(t, func(r *http.Request) string {
				switch r.URL.Path {
				case "/login":
					return `{"data":{"token":"token"}}`
				case "/series/53/extended":
					if r.URL.Query().Get("short") != "true" {
						t.Error("extended series did not request short=true")
						return ""
					}
					return fmt.Sprintf(`{"data":{"seasons":%s,"genres":%s}}`, tc.seasons, tc.genres)
				case "/series/53/episodes/official/eng":
					return fmt.Sprintf(`{"data":{"episodes":%s},"links":{"next":null}}`, tc.episodes)
				default:
					return ""
				}
			})
			catalog := New(NewStore(pool), Dependencies{Metadata: NewTMDBMetadata(tmdb.New(tmdbURL, "token")), Episodes: NewTVDBEpisodeSource(tvdb.New(tvdbURL, "key", ""))})
			ctx := t.Context()
			series, err := catalog.prepareSeries(ctx, 25, 53, "", false)
			if err != nil {
				t.Fatal(err)
			}
			id, err := catalog.store.insertSeries(ctx, series, "/series/"+tc.name, SeriesDefaults{QualityProfileID: profile, SeasonFolder: new(true)}, nil, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			var tvdbID int32
			var status, kind string
			var seasons []int32
			var rating *float32
			var votes *int32
			if err := pool.QueryRow(ctx, `SELECT tvdb_id, status::text, series_type::text, ARRAY(SELECT season_number FROM seasons WHERE series_id=$1 ORDER BY season_number), tmdb_rating, tmdb_votes FROM series WHERE id=$1`, id).Scan(&tvdbID, &status, &kind, &seasons, &rating, &votes); err != nil || tvdbID != 53 || status != "ended" || kind != string(tc.kind) || !slices.Equal(seasons, tc.want) || rating != nil || votes != nil {
				t.Fatalf("series: TVDB %d status %s kind %s seasons %v rating %v votes %v, err %v", tvdbID, status, kind, seasons, rating, votes, err)
			}
			if tc.kind == SeriesAnime {
				var aired time.Time
				var absolute *int32
				var season, runtime int32
				var title, overview string
				if err := pool.QueryRow(ctx, `SELECT season_number, absolute_number, aired_at, title, overview, runtime_minutes FROM episodes WHERE tvdb_id=88 AND series_id=$1`, id).Scan(&season, &absolute, &aired, &title, &overview, &runtime); err != nil || season != 3 || absolute != nil || !aired.Equal(time.Date(2026, 1, 6, 12, 0, 0, 0, time.UTC)) || title != "Pilot" || overview != "Pilot overview" || runtime != 25 {
					t.Fatalf("episode: season %d absolute %v aired %v %q %q runtime %d, err %v", season, absolute, aired, title, overview, runtime, err)
				}
			}
		})
	}
}
