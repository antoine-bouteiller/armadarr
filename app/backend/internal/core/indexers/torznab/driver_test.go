package torznab_test

import (
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/torznab"
)

const (
	feed    = "https://feed.example/api"
	capsXML = `<caps><searching>
<movie-search available="yes" supportedParams="q,imdbid,tmdbid"/>
<tv-search available="yes" supportedParams="q,tvdbid,season,ep"/>
</searching><categories>
<category id="2000" name="Movies"><subcat id="2040" name="HD"/></category>
<category id="5000" name="TV"><subcat id="5070" name="Anime"/></category>
<category id="7010" name="Books"><subcat id="7020" name="Foreign"/></category>
</categories></caps>`
)

type transport func(*http.Request) *http.Response

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func response(status int, headers http.Header, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: headers, Body: io.NopCloser(strings.NewReader(body))}
}

//go:embed testdata/list.synthetic.xml
var syntheticList string

//go:embed testdata/releases.golden.json
var goldenReleases []byte

//go:embed testdata/list.animetosho.recorded.xml
var animeToshoList string

//go:embed testdata/caps.animetosho.upstream.xml
var animeToshoCaps string

//go:embed testdata/releases.animetosho.golden.json
var animeToshoGolden []byte

func TestListUsesCapabilitiesAndSavedCategories(t *testing.T) {
	body := syntheticList
	var want []indexers.Release
	if err := json.Unmarshal(goldenReleases, &want); err != nil {
		t.Fatal(err)
	}
	calls := 0
	targets := []string{
		feed + "?apikey=fixture-key&source=stub&t=caps",
		feed + "?apikey=fixture-key&cat=2040%2C2045&extended=1&imdbid=0012345&source=stub&t=movie&tmdbid=24",
		feed + "?apikey=fixture-key&cat=5070&ep=3&extended=1&season=2&source=stub&t=tvsearch&tvdbid=42",
		feed + "?apikey=fixture-key&cat=5070&extended=1&season=0&source=stub&t=tvsearch&tvdbid=42",
		feed + "?apikey=fixture-key&cat=5070&ep=1&extended=1&season=0&source=stub&t=tvsearch&tvdbid=42",
		feed + "?apikey=fixture-key&cat=5070&extended=1&q=First+Title&source=stub&t=search",
		feed + "?apikey=fixture-key&extended=1&source=stub&t=search",
	}
	client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
		if calls >= len(targets) {
			t.Fatalf("unexpected request %s", r.URL)
		}
		if r.Method != http.MethodGet || r.URL.String() != targets[calls] {
			t.Errorf("request = %s %s, want GET %s", r.Method, r.URL, targets[calls])
		}
		calls++
		if calls == 1 {
			return response(200, nil, capsXML)
		}
		return response(200, nil, body)
	})}
	session, err := (torznab.Driver{}).Open([]byte(`{"url":"`+feed+`?source=stub&t=wrong&cat=99&q=unwanted","movie_categories":[2040,2045],"series_categories":[5070]}`), []byte(`{"api_key":"fixture-key"}`), client)
	if err != nil || calls != 0 {
		t.Fatalf("Open error=%v, requests=%d", err, calls)
	}
	for _, query := range []indexers.Query{
		{MediaKind: indexers.Movie, Titles: []string{"First Title"}, IMDbID: "tt0012345", TMDBID: 24},
		{MediaKind: indexers.Series, Titles: []string{"First Title"}, TVDBID: 42, TMDBID: 24, HasSeason: true, Season: 2, Episode: 3},
		{MediaKind: indexers.Series, TVDBID: 42, HasSeason: true},
		{MediaKind: indexers.Series, TVDBID: 42, HasSeason: true, Episode: 1},
		{MediaKind: indexers.Series, Titles: []string{"First Title", "Other Title"}, TMDBID: 24, HasSeason: true, Season: 2, Episode: 3},
		{},
	} {
		var got []indexers.Release
		if query.MediaKind == "" {
			got, err = session.Recent(t.Context())
		} else {
			got, err = session.Search(t.Context(), query)
		}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("list for %+v = %+v, err=%v, want %+v", query, got, err, want)
		}
	}
	if calls != len(targets) {
		t.Fatalf("requests=%d, want %d", calls, len(targets))
	}
}

func TestAnimeToshoRecording(t *testing.T) {
	var want []indexers.Release
	if err := json.Unmarshal(animeToshoGolden, &want); err != nil {
		t.Fatal(err)
	}
	var requests []string
	client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
		requests = append(requests, r.Method+" "+r.URL.String())
		if r.URL.Query().Get("t") == "caps" {
			return response(http.StatusOK, nil, animeToshoCaps)
		}
		return response(http.StatusOK, nil, animeToshoList)
	})}
	session, err := (torznab.Driver{}).Open([]byte(`{"url":"`+feed+`","movie_categories":[2020],"series_categories":[5070]}`), nil, client)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []indexers.MediaKind{indexers.Movie, indexers.Series} {
		got, err := session.Search(t.Context(), indexers.Query{MediaKind: kind, Titles: []string{"Frame Arms Girl"}, IMDbID: "tt0012345", TVDBID: 42})
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("Search %s = %+v, err=%v, want %+v", kind, got, err, want)
		}
	}
	got, err := session.Recent(t.Context())
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Recent = %+v, err=%v, want %+v", got, err, want)
	}
	wantRequests := []string{
		"GET " + feed + "?t=caps",
		"GET " + feed + "?cat=2020&extended=1&q=Frame+Arms+Girl&t=search",
		"GET " + feed + "?cat=5070&extended=1&q=Frame+Arms+Girl&t=search",
		"GET " + feed + "?extended=1&t=search",
	}
	if !reflect.DeepEqual(requests, wantRequests) {
		t.Errorf("requests = %v, want %v", requests, wantRequests)
	}
}

func TestCategoriesUsesOnlyNamedMovieAndTVBranches(t *testing.T) {
	client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
		if r.URL.String() != feed+"?apikey=fixture-key&t=caps" {
			t.Errorf("unexpected URL %s", r.URL)
		}
		return response(200, nil, capsXML)
	})}
	movie, series, err := torznab.Categories(t.Context(), client, feed, "fixture-key")
	wantMovies := []torznab.Category{{ID: 2000, Label: "Movies"}, {ID: 2040, Label: "Movies › HD"}}
	wantSeries := []torznab.Category{{ID: 5000, Label: "TV"}, {ID: 5070, Label: "TV › Anime"}}
	if err != nil || !reflect.DeepEqual(movie, wantMovies) || !reflect.DeepEqual(series, wantSeries) {
		t.Fatalf("categories=%+v / %+v, err=%v; want %+v / %+v", movie, series, err, wantMovies, wantSeries)
	}
}

func TestListFailures(t *testing.T) {
	before, channel, opened := strings.Cut(animeToshoList, "<channel>")
	_, after, closed := strings.Cut(channel, "</channel>")
	if !opened || !closed {
		t.Fatal("recorded list has no channel to remove")
	}
	for _, tc := range []struct {
		name, body string
		status     int
		headers    http.Header
		failure    indexers.Failure
	}{
		{"missing recorded channel", before + after, 200, nil, indexers.InvalidResponse},
		{"challenge", `<html><title>Just a moment...</title></html>`, 403, http.Header{"Cf-Mitigated": {"challenge"}}, indexers.Blocked},
		{"API authentication error", `<error code="100" description="Incorrect credentials"/>`, 200, nil, indexers.Unauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: transport(func(*http.Request) *http.Response { calls++; return response(tc.status, tc.headers, tc.body) })}
			session, err := (torznab.Driver{}).Open([]byte(`{"url":"`+feed+`"}`), nil, client)
			if err != nil {
				t.Fatal(err)
			}
			_, err = session.Recent(t.Context())
			var got *indexers.Error
			if !errors.As(err, &got) || got.Failure != tc.failure || calls != 1 {
				t.Fatalf("err=%v calls=%d, want %s after one request", err, calls, tc.failure)
			}
		})
	}
}

func TestCategoriesStopsCredentialedCrossOriginRedirect(t *testing.T) {
	for _, location := range []string{"https://third-party.example/caps?apikey=fixture-key", "https://cdn.feed.example/caps", "https://feed.example:8443/caps", "http://feed.example/caps?apikey=fixture-key"} {
		t.Run(location, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
				calls++
				if r.URL.Host != "feed.example" || r.URL.Scheme != "https" || calls > 1 {
					t.Fatalf("unsafe request: %s, Referer %q", r.URL, r.Referer())
				}
				return response(302, http.Header{"Location": {location}}, "")
			})}
			_, _, err := torznab.Categories(t.Context(), client, feed, "fixture-key")
			if err == nil || calls != 1 {
				t.Fatalf("categories err=%v requests=%d, want failure after initial request", err, calls)
			}
		})
	}
}

func TestSearchWithUnavailableMovieModeFallsBackToTitle(t *testing.T) {
	client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
		params := r.URL.Query()
		if params.Get("t") == "caps" {
			return response(200, nil, `<caps><searching><movie-search available="no" supportedParams="imdbid"/></searching></caps>`)
		}
		if !reflect.DeepEqual(params, url.Values{"t": {"search"}, "q": {"Only Title"}, "extended": {"1"}}) {
			t.Errorf("query=%v", params)
		}
		return response(200, nil, `<rss><channel/></rss>`)
	})}
	session, err := (torznab.Driver{}).Open([]byte(`{"url":"`+feed+`"}`), nil, client)
	if err != nil {
		t.Fatal(err)
	}
	got, err := session.Search(t.Context(), indexers.Query{MediaKind: indexers.Movie, Titles: []string{"Only Title"}, IMDbID: "tt0012345", Year: 2026})
	if err != nil || len(got) != 0 {
		t.Fatalf("list=%+v err=%v, want an empty successful list", got, err)
	}
}

func TestFetchMagnetOrFile(t *testing.T) {
	const magnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"
	const enclosure = "/download/fixture?apikey=fixture-key"
	const file = "d4:infod4:name7:fixtureee"
	calls := 0
	client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
		calls++
		if r.Method != http.MethodGet || r.URL.String() != "https://feed.example"+enclosure {
			t.Fatalf("request = %s %s, want GET with original same-origin enclosure key", r.Method, r.URL)
		}
		return response(http.StatusOK, nil, file)
	})}
	session, err := (torznab.Driver{}).Open([]byte(`{"url":"`+feed+`"}`), []byte(`{"api_key":"fixture-key"}`), client)
	if err != nil {
		t.Fatal(err)
	}
	got, err := session.Fetch(t.Context(), indexers.Release{Magnet: magnet, TorrentURL: enclosure})
	if err != nil || got.Magnet != magnet || len(got.File) != 0 || calls != 0 {
		t.Fatalf("Fetch with magnet = %+v, err=%v, requests=%d; want just magnet and no request", got, err, calls)
	}
	got, err = session.Fetch(t.Context(), indexers.Release{TorrentURL: enclosure})
	if err != nil || got.Magnet != "" || string(got.File) != file || calls != 1 {
		t.Fatalf("Fetch with enclosure = %+v, err=%v, requests=%d; want just file and one request", got, err, calls)
	}
}

func TestFetchDoesNotDiscloseEnclosureKeys(t *testing.T) {
	const protected = "https://feed.example/download?apikey=fixture-key"
	for _, tc := range []struct {
		name, enclosure, secrets string
		wantRequests             []string
	}{
		{"authenticated off-origin enclosure", "https://cdn.feed.example/download/fixture-key", `{"api_key":"fixture-key"}`, nil},
		{"public off-origin enclosure with key", "https://cdn.feed.example/download?apikey=fixture-key", "", nil},
		{"authenticated redirect", protected, `{"api_key":"fixture-key"}`, []string{protected, "https://feed.example/redirect"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests []string
			client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
				if len(requests) >= len(tc.wantRequests) || r.URL.String() != tc.wantRequests[len(requests)] || r.Referer() != "" {
					t.Fatalf("unsafe request %s, Referer %q", r.URL, r.Referer())
				}
				requests = append(requests, r.URL.String())
				location := "/redirect"
				if len(requests) == 2 {
					location = "https://cdn.feed.example/download?apikey=fixture-key"
				}
				return response(http.StatusFound, http.Header{"Location": {location}}, "")
			})}
			session, err := (torznab.Driver{}).Open([]byte(`{"url":"`+feed+`"}`), json.RawMessage(tc.secrets), client)
			if err != nil {
				t.Fatal(err)
			}
			got, err := session.Fetch(t.Context(), indexers.Release{TorrentURL: tc.enclosure})
			var failure *indexers.Error
			if !errors.As(err, &failure) || failure.Failure != indexers.InvalidResponse || strings.Contains(err.Error(), "fixture-key") ||
				got.Magnet != "" || len(got.File) != 0 || !reflect.DeepEqual(requests, tc.wantRequests) {
				t.Fatalf("Fetch = %+v, err=%v, requests=%v; want sanitized invalid_response and requests %v", got, err, requests, tc.wantRequests)
			}
		})
	}
}

func TestFetchRejectsOversizedTorrent(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
		calls++
		if r.URL.String() != "https://feed.example/download" {
			t.Fatalf("unexpected request %s", r.URL)
		}
		return response(http.StatusOK, nil, strings.Repeat("0", (8<<20)+1))
	})}
	session, err := (torznab.Driver{}).Open([]byte(`{"url":"`+feed+`"}`), nil, client)
	if err != nil {
		t.Fatal(err)
	}
	got, err := session.Fetch(t.Context(), indexers.Release{TorrentURL: "/download"})
	var failure *indexers.Error
	if !errors.As(err, &failure) || failure.Failure != indexers.InvalidResponse || got.Magnet != "" || len(got.File) != 0 || calls != 1 {
		t.Fatalf("Fetch returned magnet=%q, %d bytes, err=%v, requests=%d; want invalid_response after one request", got.Magnet, len(got.File), err, calls)
	}
}

func TestOpenRejectsInvalidFeedURLWithoutRequest(t *testing.T) {
	for _, raw := range []string{"", "/api", "ftp://feed.example/api", "https://user@feed.example/api", "https://feed.example/api#fragment", "https://feed.example/api?APIKey=hidden"} {
		t.Run(raw, func(t *testing.T) {
			settings, err := json.Marshal(map[string]string{"url": raw})
			if err != nil {
				t.Fatal(err)
			}
			client := &http.Client{Transport: transport(func(*http.Request) *http.Response { t.Fatal("Open made a request"); return nil })}
			if _, err := (torznab.Driver{}).Open(settings, nil, client); err == nil {
				t.Fatal("Open accepted an invalid feed URL")
			}
		})
	}
}
