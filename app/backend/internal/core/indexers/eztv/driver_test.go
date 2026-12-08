package eztv_test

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
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/eztv"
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
		{"episode", "/search/ShowCase-TV-S02E03", indexers.Query{MediaKind: indexers.Series, Titles: []string{"Show-Case &TV", "Ignored"}, Season: 2, Episode: 3}},
		{"season", "/search/Show-Case", indexers.Query{MediaKind: indexers.Series, Titles: []string{"Show Case"}, Season: 2}},
		{"recent", "/home", indexers.Query{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
				calls++
				if r.Method != http.MethodGet || r.URL.String() != "https://mirror.example"+tc.path {
					t.Errorf("request = %s %s", r.Method, r.URL)
				}
				layout, err := r.Cookie("layout")
				if err != nil || layout.Value != "def_wlinks" {
					t.Errorf("listing layout = %v, err = %v", layout, err)
				}
				return page(http.StatusOK, string(fixture))
			})}
			session, err := (eztv.Driver{}).Open(json.RawMessage(`{"url":"https://mirror.example"}`), nil, client)
			if err != nil || calls != 0 {
				t.Fatalf("Open: err=%v, requests=%d", err, calls)
			}
			started := time.Now()
			var got []indexers.Release
			if tc.query.MediaKind == "" {
				got, err = session.Recent(t.Context())
			} else {
				got, err = session.Search(t.Context(), tc.query)
			}
			if err != nil || calls != 1 || len(got) != 1 {
				t.Fatalf("list = %+v, err=%v, requests=%d; want one mapped release from one request", got, err, calls)
			}
			published := got[0].PublishedAt
			if published.Before(started.Add(-3*time.Hour)) || published.After(time.Now().Add(-3*time.Hour)) {
				t.Errorf("PublishedAt = %v, want three hours ago", published)
			}
			got[0].PublishedAt = time.Time{}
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

func TestRecentEmptyAndFailedLists(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   indexers.Failure
	}{
		{"empty list", http.StatusOK, `<table class="forum_header_border"><tr><th>Latest</th></tr></table>`, ""},
		{"missing container", http.StatusOK, strings.Replace(string(readFixture(t, "list.synthetic.html")), "layout forum_header_border", "layout", 1), indexers.InvalidResponse},
		{"challenge", http.StatusForbidden, "Challenge", indexers.Blocked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
				requests++
				if r.URL.String() != "https://eztvx.to/home" {
					t.Errorf("default request URL = %s", r.URL)
				}
				resp := page(tc.status, tc.body)
				if tc.status == http.StatusForbidden {
					resp.Header.Set("Cf-Mitigated", "challenge")
				}
				return resp
			})}
			session, err := (eztv.Driver{}).Open(nil, nil, client)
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
		if _, err := (eztv.Driver{}).Open(json.RawMessage(settings), nil, client); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("Open error = %v; want a redacted validation error", err)
		}
	}
}

func TestFetchReturnsMagnetWithoutRequest(t *testing.T) {
	client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
		t.Fatalf("Fetch unexpectedly tried to request %s", r.URL)
		return nil
	})}
	session, err := (eztv.Driver{}).Open(nil, nil, client)
	if err != nil {
		t.Fatal(err)
	}
	const magnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"
	got, err := session.Fetch(t.Context(), indexers.Release{Magnet: magnet})
	if err != nil || got.Magnet != magnet || len(got.File) != 0 {
		t.Fatalf("Fetch = %+v, err=%v, want just the magnet", got, err)
	}
}
