package nyaa_test

import (
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/nyaa"
)

type transport func(*http.Request) *http.Response

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

//go:embed testdata/list.synthetic.xml
var syntheticList string

//go:embed testdata/releases.golden.json
var syntheticGolden []byte

//go:embed testdata/list.recorded.xml
var recordedList string

//go:embed testdata/releases.recorded.json
var recordedGolden []byte

func TestList(t *testing.T) {
	for _, tc := range []struct {
		name, settings, target string
		query                  indexers.Query
		body                   string
		golden                 []byte
	}{
		{"movie defaults", "", "https://nyaa.si/?c=0_0&f=0&page=rss&q=Sample+%26+Friends+2026", indexers.Query{MediaKind: indexers.Movie, Titles: []string{"Sample & Friends", "Ignored"}, Year: 2026}, recordedList, recordedGolden},
		{"series episode", `{"url":"https://nyaa.example","category":"1_2","filter":2}`, "https://nyaa.example/?c=1_2&f=2&page=rss&q=Sample+S02E03", indexers.Query{MediaKind: indexers.Series, Titles: []string{"Sample"}, HasSeason: true, Season: 2, Episode: 3}, recordedList, recordedGolden},
		{"series season", "", "https://nyaa.si/?c=0_0&f=0&page=rss&q=Sample+S02", indexers.Query{MediaKind: indexers.Series, Titles: []string{"Sample"}, HasSeason: true, Season: 2}, syntheticList, syntheticGolden},
		{"recent", `{"url":"https://nyaa.example","category":"1_2","filter":1}`, "https://nyaa.example/?c=1_2&f=1&page=rss&q=", indexers.Query{}, recordedList, recordedGolden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
				calls++
				if r.Method != http.MethodGet || r.URL.String() != tc.target {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL, tc.target)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.body))}
			})}
			session, err := (nyaa.Driver{}).Open(json.RawMessage(tc.settings), nil, client)
			if err != nil || calls != 0 {
				t.Fatalf("Open error=%v, requests=%d", err, calls)
			}
			var got []indexers.Release
			if tc.query.MediaKind == "" {
				got, err = session.Recent(t.Context())
			} else {
				got, err = session.Search(t.Context(), tc.query)
			}
			var want []indexers.Release
			if err := json.Unmarshal(tc.golden, &want); err != nil {
				t.Fatal(err)
			}
			if err != nil || calls != 1 || !reflect.DeepEqual(got, want) {
				t.Fatalf("list=%+v error=%v requests=%d, want %+v from one request", got, err, calls, want)
			}
		})
	}
}

func TestListFailures(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		headers    http.Header
		want       indexers.Failure
	}{
		{"missing channel", strings.NewReplacer("<channel>", "", "</channel>", "").Replace(recordedList), 200, nil, indexers.InvalidResponse},
		{"challenge", `<html><title>Just a moment...</title></html>`, 403, http.Header{"Cf-Mitigated": {"challenge"}}, indexers.Blocked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: transport(func(*http.Request) *http.Response {
				calls++
				return &http.Response{StatusCode: tc.status, Header: tc.headers, Body: io.NopCloser(strings.NewReader(tc.body))}
			})}
			session, err := (nyaa.Driver{}).Open(nil, nil, client)
			if err != nil {
				t.Fatal(err)
			}
			_, err = session.Recent(t.Context())
			var failure *indexers.Error
			if !errors.As(err, &failure) || failure.Failure != tc.want || calls != 1 {
				t.Fatalf("error=%v requests=%d, want %s after one request", err, calls, tc.want)
			}
		})
	}
}

func TestFetchTorrentFile(t *testing.T) {
	const source = "https://downloads.example/download/3.torrent"
	const file = "d4:infod4:name7:fixtureee"
	for _, tc := range []struct {
		name, source, body string
		wantRequests       int
		wantFailure        indexers.Failure
	}{
		{"public file from mirror's download host", source, file, 1, ""},
		{"credentialed download URL", source + "?passkey=fixture-key", "", 0, indexers.InvalidResponse},
		{"oversized file", source, strings.Repeat("0", (8<<20)+1), 1, indexers.InvalidResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
				calls++
				if calls > tc.wantRequests || r.Method != http.MethodGet || r.URL.String() != source {
					t.Fatalf("unexpected request %s %s", r.Method, r.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.body))}
			})}
			session, err := (nyaa.Driver{}).Open([]byte(`{"url":"https://nyaa.example"}`), nil, client)
			if err != nil {
				t.Fatal(err)
			}
			got, err := session.Fetch(t.Context(), indexers.Release{TorrentURL: tc.source})
			if calls != tc.wantRequests || got.Magnet != "" {
				t.Fatalf("Fetch returned magnet=%q, requests=%d; want no magnet and %d requests", got.Magnet, calls, tc.wantRequests)
			}
			if tc.wantFailure == "" {
				if err != nil || string(got.File) != file {
					t.Fatalf("Fetch returned file=%q, err=%v; want original file", got.File, err)
				}
				return
			}
			var failure *indexers.Error
			if !errors.As(err, &failure) || failure.Failure != tc.wantFailure || strings.Contains(err.Error(), "fixture-key") || len(got.File) != 0 {
				t.Fatalf("Fetch returned %d bytes, err=%v; want sanitized %s", len(got.File), err, tc.wantFailure)
			}
		})
	}
}

func TestOpenRejectsInvalidSettings(t *testing.T) {
	for _, raw := range []string{`{"url":"relative"}`, `{"url":"https://user@nyaa.example"}`, `{"category":"1_99"}`, `{"filter":3}`} {
		t.Run(raw, func(t *testing.T) {
			client := &http.Client{Transport: transport(func(*http.Request) *http.Response { t.Fatal("Open made a request"); return nil })}
			if _, err := (nyaa.Driver{}).Open(json.RawMessage(raw), nil, client); err == nil {
				t.Fatal("Open accepted invalid settings")
			}
		})
	}
}
