package limetorrents_test

import (
	"embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/limetorrents"
)

func TestList(t *testing.T) {
	fixture := readFixture(t, "list.synthetic.html")
	var want []indexers.Release
	if err := json.Unmarshal(readFixture(t, "releases.golden.json"), &want); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path string
		query      indexers.Query
	}{
		{"episode", "/search/all/Fixture%20Show%20S02E03/date/1/", indexers.Query{MediaKind: indexers.Series, Titles: []string{"Fixture Show", "Ignored"}, Season: 2, Episode: 3}},
		{"season", "/search/all/Fixture%20Show/date/1/", indexers.Query{MediaKind: indexers.Series, Titles: []string{"Fixture Show"}, Season: 2}},
		{"movie", "/search/all/Fixture%20&%20Movie%20%2F%20Alt%202025/date/1/", indexers.Query{MediaKind: indexers.Movie, Titles: []string{"Fixture & Movie / Alt", "Ignored"}, Year: 2025}},
		{"recent", "/latest100", indexers.Query{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
				calls++
				if r.Method != http.MethodGet || r.URL.String() != "https://mirror.example"+tc.path {
					t.Errorf("request = %s %s", r.Method, r.URL)
				}
				return page(http.StatusOK, string(fixture))
			})}
			session, err := (limetorrents.Driver{}).Open(json.RawMessage(`{"url":"https://mirror.example"}`), nil, client)
			if err != nil || calls != 0 {
				t.Fatalf("Open: err=%v, requests=%d", err, calls)
			}
			started := time.Now().UTC()
			var got []indexers.Release
			if tc.query.MediaKind == "" {
				got, err = session.Recent(t.Context())
			} else {
				got, err = session.Search(t.Context(), tc.query)
			}
			if err != nil || calls != 1 || len(got) != 2 {
				t.Fatalf("list = %+v, err=%v, requests=%d; want two releases from one listing request", got, err, calls)
			}
			if published := got[0].PublishedAt; published.Before(started.Add(-48*time.Hour)) || published.After(time.Now().Add(-48*time.Hour)) {
				t.Errorf("PublishedAt = %v, want two days ago", published)
			}
			if published := got[1].PublishedAt; published.Before(started.AddDate(0, -1, 0)) || published.After(time.Now().UTC().AddDate(0, -1, 0)) {
				t.Errorf("PublishedAt = %v, want one month ago", published)
			}
			got[0].PublishedAt, got[1].PublishedAt = time.Time{}, time.Time{}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("list = %+v, want %+v", got, want)
			}
		})
	}
}

type transport func(*http.Request) *http.Response

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func page(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader(body))}
}

//go:embed testdata
var fixtures embed.FS

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := fixtures.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestFetch(t *testing.T) {
	const details = "https://mirror.example/Fixture-Movie-torrent-42.html"
	const source = "https://itorrents.net/torrent/0123456789ABCDEF0123456789ABCDEF01234567.torrent"
	const magnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=fixture"
	const file = "d4:infod4:name7:fixtureee"
	full := string(readFixture(t, "details.synthetic.html"))
	fallback := strings.Split(full, "\n<a class=\"button csprite_dltorrent\" href=\"magnet:")[0]
	for _, tc := range []struct {
		name, body   string
		wantRequests []string
		want         indexers.Torrent
	}{
		{"magnet preferred", full, []string{details}, indexers.Torrent{Magnet: magnet}},
		{"iTorrents fallback", fallback, []string{details, source}, indexers.Torrent{File: []byte(file)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests []string
			client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
				requests = append(requests, r.URL.String())
				if r.Method != http.MethodGet {
					t.Errorf("request method = %s, want GET", r.Method)
				}
				switch r.URL.String() {
				case details:
					return page(http.StatusOK, tc.body)
				case source:
					return page(http.StatusOK, file)
				default:
					return page(http.StatusNotFound, "")
				}
			})}
			session, err := (limetorrents.Driver{}).Open(json.RawMessage(`{"url":"https://mirror.example"}`), nil, client)
			if err != nil {
				t.Fatal(err)
			}
			got, err := session.Fetch(t.Context(), indexers.Release{DetailsURL: details})
			if err != nil || !reflect.DeepEqual(got, tc.want) || !reflect.DeepEqual(requests, tc.wantRequests) {
				t.Fatalf("Fetch = %+v, err=%v, requests=%v; want %+v and %v", got, err, requests, tc.want, tc.wantRequests)
			}
		})
	}
}

func TestRecentEmptyAndFailedLists(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   indexers.Failure
	}{
		{"empty list", http.StatusOK, `<table class="table2"><tr><th>Added</th></tr></table>`, ""},
		{"missing container", http.StatusOK, strings.Replace(string(readFixture(t, "list.synthetic.html")), "table2", "unrelated", 1), indexers.InvalidResponse},
		{"challenge", http.StatusForbidden, "Challenge", indexers.Blocked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
				requests++
				if r.URL.String() != "https://www.limetorrents.fun/latest100" {
					t.Errorf("default request URL = %s", r.URL)
				}
				resp := page(tc.status, tc.body)
				if tc.status == http.StatusForbidden {
					resp.Header.Set("Cf-Mitigated", "challenge")
				}
				return resp
			})}
			session, err := (limetorrents.Driver{}).Open(nil, nil, client)
			if err != nil || requests != 0 {
				t.Fatalf("Open: err=%v, requests=%d", err, requests)
			}
			got, err := session.Recent(t.Context())
			var failure *indexers.Error
			if len(got) != 0 || requests != 1 || (tc.want == "" && err != nil) ||
				(tc.want != "" && (!errors.As(err, &failure) || failure.Failure != tc.want)) {
				t.Fatalf("Recent = %+v, err=%v, requests=%d; want no rows, failure %q and one request", got, err, requests, tc.want)
			}
		})
	}
}

func TestOpenRejectsInvalidSettingsWithoutIO(t *testing.T) {
	client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
		t.Fatalf("Open unexpectedly tried to request %s", r.URL)
		return nil
	})}
	for _, settings := range []string{`{"url":5}`, `{"url":"/relative"}`, `{"url":"https://user:secret@mirror.example"}`} {
		if _, err := (limetorrents.Driver{}).Open(json.RawMessage(settings), nil, client); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("Open error = %v; want a redacted validation error", err)
		}
	}
}

func TestFetchRejectsInvalidTargetsAndOversizedFiles(t *testing.T) {
	const details = "https://mirror.example/Fixture-Movie-torrent-42.html"
	const source = "https://itorrents.net/torrent/fixture.torrent"
	const outside = "https://outside.example/Fixture-Movie-torrent-42.html"
	const links = `<a class="csprite_dltorrent" href="` + source + `">iTorrents</a>`
	for _, tc := range []struct {
		name, detailsURL, body, redirectAt string
		wantRequests                       []string
	}{
		{"details off mirror", outside, "", "", nil},
		{"details redirect off mirror", details, "", details, []string{details}},
		{"file link off iTorrents", details, strings.Replace(links, "itorrents.net", "outside.example", 1), "", []string{details}},
		{"file redirect off iTorrents", details, links, source, []string{details, source}},
		{"file exceeds limit", details, links, "", []string{details, source}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests []string
			client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
				target := r.URL.String()
				requests = append(requests, target)
				if target == tc.redirectAt {
					resp := page(http.StatusFound, "")
					resp.Header.Set("Location", outside)
					return resp
				}
				switch target {
				case details:
					return page(http.StatusOK, tc.body)
				case source:
					return page(http.StatusOK, strings.Repeat("0", 9<<20))
				default:
					t.Errorf("unexpected network request to %s", target)
					return page(http.StatusNotFound, "")
				}
			})}
			session, err := (limetorrents.Driver{}).Open(json.RawMessage(`{"url":"https://mirror.example"}`), nil, client)
			if err != nil {
				t.Fatal(err)
			}
			got, err := session.Fetch(t.Context(), indexers.Release{DetailsURL: tc.detailsURL})
			var failure *indexers.Error
			if !errors.As(err, &failure) || failure.Failure != indexers.InvalidResponse || got.Magnet != "" || len(got.File) != 0 || !reflect.DeepEqual(requests, tc.wantRequests) {
				t.Fatalf("Fetch returned magnet=%q, %d bytes, err=%v, requests=%v; want invalid_response and requests %v", got.Magnet, len(got.File), err, requests, tc.wantRequests)
			}
		})
	}
}
