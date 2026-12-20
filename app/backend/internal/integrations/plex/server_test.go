package plex_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/plex"
)

func TestReadSectionsAndScanFolder(t *testing.T) {
	const folder = "/media/movies/A & B (2020) {tmdb-1}"
	var scans atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/library/sections":
			checkRequest(t, r, "GET", "/library/sections", "S", nil)
			fmt.Fprint(w, `{"MediaContainer":{"size":2,"Directory":[
				{"key":"3","type":"movie","refreshing":true,"Location":[{"id":7,"path":"/media/movies"},{"id":8,"path":"/media/kids"}]},
				{"key":"4","type":"show","Location":[{"id":9,"path":"/media/tv"}]}]}}`)
		case "/library/sections/3/refresh":
			checkRequest(t, r, "GET", "/library/sections/3/refresh", "S", url.Values{"path": {folder}})
			scans.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected section request: %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := plex.New(server.URL, server.Client())

	sections, err := client.ListSections(t.Context(), clientID, "S")
	want := []plex.Section{
		{Key: "3", Type: "movie", Refreshing: true, Locations: []plex.Location{{Path: "/media/movies"}, {Path: "/media/kids"}}},
		{Key: "4", Type: "show", Locations: []plex.Location{{Path: "/media/tv"}}},
	}
	if err != nil || !reflect.DeepEqual(sections, want) {
		t.Fatalf("sections = %+v, %v; want %+v", sections, err, want)
	}
	if err := client.ScanFolder(t.Context(), clientID, "S", sections[0].Key, folder); err != nil {
		t.Fatal(err)
	}
	if got := scans.Load(); got != 1 {
		t.Errorf("folder scans = %d, want 1", got)
	}
}

func TestReadSetAndRefreshItemLanguage(t *testing.T) {
	var writes, refreshes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/library/metadata/32":
			checkRequest(t, r, "GET", "/library/metadata/32", "S", url.Values{"includePreferences": {"1"}})
			fmt.Fprint(w, `{"MediaContainer":{"size":1,"Metadata":[{"ratingKey":"32","Preferences":{"size":2,"Setting":[
				{"id":"useOriginalTitle","value":true},{"id":"languageOverride","value":"de-DE","default":""}]}}]}}`)
		case "/library/metadata/old-key":
			checkRequest(t, r, "GET", "/library/metadata/old-key", "S", url.Values{"includePreferences": {"1"}})
			w.WriteHeader(http.StatusNotFound)
		case "/library/metadata/32/prefs":
			want := "fr-FR"
			if writes.Add(1) == 2 {
				want = ""
			}
			checkRequest(t, r, "PUT", "/library/metadata/32/prefs", "S", url.Values{"languageOverride": {want}})
			w.WriteHeader(http.StatusNoContent)
		case "/library/metadata/32/refresh":
			checkRequest(t, r, "PUT", "/library/metadata/32/refresh", "S", nil)
			refreshes.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected item request: %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := plex.New(server.URL, server.Client())

	item, err := client.ReadItem(t.Context(), clientID, "S", "32")
	if err != nil || item.RatingKey != "32" || item.LanguageOverride() != "de-DE" {
		t.Fatalf("read item = %+v, %v", item, err)
	}
	if _, err := client.ReadItem(t.Context(), clientID, "S", "old-key"); err != nil {
		var status *plex.HTTPError
		if !errors.As(err, &status) || status.StatusCode != http.StatusNotFound {
			t.Errorf("missing item status = %v", err)
		}
	} else {
		t.Error("missing item did not report an error")
	}
	for _, override := range []string{"fr-FR", ""} {
		if err := client.SetLanguageOverride(t.Context(), clientID, "S", item.RatingKey, override); err != nil {
			t.Fatal(err)
		}
	}
	if err := client.RefreshItem(t.Context(), clientID, "S", item.RatingKey); err != nil {
		t.Fatal(err)
	}
	if w, r := writes.Load(), refreshes.Load(); w != 2 || r != 1 {
		t.Errorf("preference writes = %d, refreshes = %d; want 2 and 1", w, r)
	}
}

func TestListEpisodesWithPartsButNoStreams(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkRequest(t, r, "GET", "/library/metadata/9/allLeaves", "S", nil)
		fmt.Fprint(w, `{"MediaContainer":{"size":1,"Metadata":[{"ratingKey":"91","Media":[{"id":7,"Part":[
			{"id":111,"file":"/media/tv/episode.mkv"}]}]}]}}`)
	}))
	defer server.Close()

	episodes, err := plex.New(server.URL, server.Client()).ListEpisodes(t.Context(), clientID, "S", "9")
	want := []plex.Item{{RatingKey: "91", Media: []plex.Media{{Parts: []plex.Part{{ID: "111", File: "/media/tv/episode.mkv"}}}}}}
	if err != nil || !reflect.DeepEqual(episodes, want) {
		t.Fatalf("episodes = %+v, %v; want %+v", episodes, err, want)
	}
}

func TestReadAndSetStreamsForOnePartAsUser(t *testing.T) {
	queries := []url.Values{
		{"audioStreamID": {"32"}, "subtitleStreamID": {"34"}},
		{"subtitleStreamID": {"0"}},
		{"audioStreamID": {"32"}},
	}
	writes := make(chan url.Values, len(queries))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/library/metadata/91":
			checkRequest(t, r, "GET", "/library/metadata/91", "U", nil)
			fmt.Fprint(w, `{"MediaContainer":{"size":1,"Metadata":[{"ratingKey":"91","Media":[{"Part":[
				{"id":111,"file":"/media/movie.mkv","Stream":[{"id":31,"streamType":2,"languageCode":"eng","selected":true},
				{"id":32,"streamType":2,"languageCode":"fra"},{"id":"34","streamType":3,"languageCode":"fra","forced":true}]}]}]}]}}`)
		case "/library/parts/111":
			checkRequest(t, r, "PUT", "/library/parts/111", "U", r.URL.Query())
			select {
			case writes <- r.URL.Query():
			default:
				t.Error("unexpected additional part write")
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected stream request: %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := plex.New(server.URL, server.Client())

	item, err := client.ReadStreams(t.Context(), clientID, "U", "91")
	if err != nil || len(item.Media) != 1 || len(item.Media[0].Parts) != 1 {
		t.Fatalf("read streams = %+v, %v", item, err)
	}
	part := item.Media[0].Parts[0]
	want := []plex.Stream{
		{ID: "31", StreamType: 2, LanguageCode: "eng", Selected: true},
		{ID: "32", StreamType: 2, LanguageCode: "fra"},
		{ID: "34", StreamType: 3, LanguageCode: "fra", Forced: true},
	}
	if part.ID != "111" || !reflect.DeepEqual(part.Streams, want) {
		t.Fatalf("part = %+v, want streams %+v", part, want)
	}
	for _, selection := range [][2]string{{part.Streams[1].ID, part.Streams[2].ID}, {"", "0"}, {part.Streams[1].ID, ""}} {
		if err := client.SetStreams(t.Context(), clientID, "U", part.ID, selection[0], selection[1]); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range queries {
		select {
		case got := <-writes:
			if !reflect.DeepEqual(got, want) {
				t.Errorf("stream write query = %v, want %v", got, want)
			}
		default:
			t.Errorf("missing stream write with query %v", want)
		}
	}
}
