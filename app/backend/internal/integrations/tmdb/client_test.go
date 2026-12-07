package tmdb_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tmdb"
)

func TestTMDBEndpointsSendLanguageAndKindSpecificParameters(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		wantLanguage := "en-US"
		if strings.HasPrefix(r.URL.Path, "/3/find/") {
			wantLanguage = ""
		}
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer t-test" || query.Get("language") != wantLanguage {
			t.Errorf("unexpected TMDB request: %s %s %v", r.Method, r.URL, r.Header)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var body string
		switch r.URL.Path {
		case "/3/movie/17":
			if query.Get("append_to_response") == "alternative_titles,release_dates,external_ids,translations" {
				body = `{"id":17,"title":"Film"}`
			}
		case "/3/tv/27":
			if query.Get("append_to_response") == "alternative_titles,external_ids,translations" {
				body = `{"id":27,"name":"Show","external_ids":{"tvdb_id":39}}`
			}
		case "/3/search/movie":
			if query.Get("query") == "A & B" && query.Get("year") == "2025" && !query.Has("first_air_date_year") {
				body = `{"results":[{"id":17,"title":"Film","release_date":"2025-01-02"}]}`
			}
		case "/3/search/tv":
			if query.Get("query") == "Show" && (query.Get("first_air_date_year") == "2020" || (!query.Has("first_air_date_year") && !query.Has("year"))) && !query.Has("year") {
				body = `{"results":[{"id":27,"name":"Show","first_air_date":"2020-01-02"}]}`
			}
		case "/3/find/tt7":
			if query.Get("external_source") == "imdb_id" {
				body = `{"movie_results":[{"id":17}],"tv_results":[{"id":27}]}`
			}
		case "/3/find/39":
			if query.Get("external_source") == "tvdb_id" {
				body = `{"tv_results":[{"id":27},{"id":31}]}`
			}
		default:
			http.NotFound(w, r)
			return
		}
		if body == "" {
			t.Errorf("unexpected query: %s", r.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, body)
	}))
	t.Cleanup(provider.Close)
	client := tmdb.New(provider.URL+"/3", "t-test")
	ctx := t.Context()
	if movie, err := client.Movie(ctx, 17, "en-US"); err != nil || movie.Title != "Film" {
		t.Fatalf("movie: %+v %v", movie, err)
	}
	if series, err := client.Series(ctx, 27, "en-US"); err != nil || series.ExternalIDs.TVDBID != 39 {
		t.Fatalf("series: %+v %v", series, err)
	}
	if _, err := client.Movie(ctx, 18, "en-US"); !errors.Is(err, tmdb.ErrNotFound) {
		t.Fatalf("404: %v", err)
	}
	if results, err := client.SearchMovies(ctx, "A & B", 2025, "en-US"); err != nil || len(results) != 1 || results[0].ReleaseDate != "2025-01-02" {
		t.Fatalf("movie search: %+v %v", results, err)
	}
	for _, year := range []int{2020, 0} {
		if results, err := client.SearchSeries(ctx, "Show", year, "en-US"); err != nil || len(results) != 1 || results[0].FirstAirDate != "2020-01-02" {
			t.Fatalf("series search: %+v %v", results, err)
		}
	}
	if result, err := client.Find(ctx, tmdb.IMDb, "tt7"); err != nil || len(result.Movies) != 1 || result.Movies[0].ID != 17 {
		t.Fatalf("IMDb lookup: %+v %v", result, err)
	}
	if result, err := client.Find(ctx, tmdb.TVDB, "39"); err != nil || len(result.Series) != 2 || result.Series[1].ID != 31 {
		t.Fatalf("TVDB lookup: %+v %v", result, err)
	}
}
