package tmdb_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tmdb"
)

func TestDiscoverClientHandlesEmptyAndInvalidProviderResponses(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("TMDB call was not authenticated: %s", r.URL)
		}
		switch r.URL.Path {
		case "/3/movie/upcoming":
			_, _ = fmt.Fprint(w, `{"results":[]}`)
		case "/3/search/multi":
			if r.URL.Query().Get("query") != "A & B#1" {
				t.Errorf("query did not round-trip: %s", r.URL)
			}
			_, _ = fmt.Fprint(w, `{"results": `)
		case "/3/person/1":
			http.NotFound(w, r)
		case "/3/tv/1":
			_, _ = fmt.Fprint(w, `{"id":1,"name":"Show","next_episode_to_air":null,"external_ids":{"tvdb_id":null}}`)
		default:
			t.Errorf("unexpected provider call: %s", r.URL)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(provider.Close)
	client := tmdb.New(provider.URL+"/3", "secret")
	ctx := t.Context()
	if items, err := client.List(ctx, tmdb.UpcomingMovies, "en-US"); err != nil || len(items) != 0 {
		t.Fatalf("empty list = %v, %v", items, err)
	}
	if _, err := client.SearchMulti(ctx, "A & B#1", "en-US"); err == nil {
		t.Fatal("multi-search accepted invalid JSON")
	}
	if _, err := client.Person(ctx, 1, "en-US"); !errors.Is(err, tmdb.ErrNotFound) {
		t.Fatalf("missing person = %v", err)
	}
	if result, err := client.Title(ctx, tmdb.MediaSeries, 1, "en-US", "en"); err != nil || result.Name != "Show" || result.NextEpisode.AirDate != "" || result.ExternalIDs.TVDBID != 0 {
		t.Fatalf("null title details = %+v, %v", result, err)
	}
	if _, err := client.Title(ctx, tmdb.MediaPerson, 1, "en-US", "en"); err == nil {
		t.Fatal("title details accepted person kind")
	}
}
