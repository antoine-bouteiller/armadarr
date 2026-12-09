package yggreborn_test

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
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/yggreborn"
)

const (
	api        = "https://api.yggreborn.org/api"
	stubConfig = `{"passkey":"fixture-key"}`
	enclosure  = "https://www.yggreborn.org/download/fixture?t=get&token=fixture-token&apikey=fixture-key"
)

type transport func(*http.Request) *http.Response

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func response(status int, headers http.Header, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: headers, Body: io.NopCloser(strings.NewReader(body))}
}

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
		name, params string
		query        indexers.Query
		body         string
		golden       []byte
	}{
		{"movie", "apikey=fixture-key&cat=2000&q=Sample+Film+2026&t=search", indexers.Query{MediaKind: indexers.Movie, Titles: []string{"Sample Film", "Ignored"}, Year: 2026, TMDBID: 42}, recordedList, recordedGolden},
		{"series episode", "apikey=fixture-key&cat=5000&q=Sample+Series+S02E03&t=search", indexers.Query{MediaKind: indexers.Series, Titles: []string{"Sample Series"}, HasSeason: true, Season: 2, Episode: 3}, recordedList, recordedGolden},
		{"series season", "apikey=fixture-key&cat=5000&q=Sample+Series+S02&t=search", indexers.Query{MediaKind: indexers.Series, Titles: []string{"Sample Series"}, HasSeason: true, Season: 2}, syntheticList, syntheticGolden},
		{"recent", "apikey=fixture-key&cat=2000%2C5000&t=search", indexers.Query{}, recordedList, recordedGolden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
				calls++
				if r.Method != http.MethodGet || r.URL.String() != api+"?"+tc.params {
					t.Errorf("request=%s %s, want GET %s?%s", r.Method, r.URL, api, tc.params)
				}
				return response(200, nil, tc.body)
			})}
			session, err := (yggreborn.Driver{}).Open(nil, []byte(stubConfig), client)
			if err != nil || calls != 0 {
				t.Fatalf("Open error=%v requests=%d", err, calls)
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
		failure    indexers.Failure
	}{
		{"missing channel", strings.NewReplacer("<channel>", "", "</channel>", "").Replace(recordedList), 200, nil, indexers.InvalidResponse},
		{"challenge", `<html><title>Just a moment...</title></html>`, 503, http.Header{"Cf-Mitigated": {"challenge"}}, indexers.Blocked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: transport(func(*http.Request) *http.Response { calls++; return response(tc.status, tc.headers, tc.body) })}
			session, err := (yggreborn.Driver{}).Open(nil, []byte(stubConfig), client)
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

func TestFetchUsesPasskeyedEnclosure(t *testing.T) {
	const file = "d4:infodee"
	calls := 0
	client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
		calls++
		if calls == 1 && r.URL.Host == "api.yggreborn.org" {
			return response(200, nil, recordedList)
		}
		if calls != 2 || r.Method != http.MethodGet || r.URL.String() != enclosure {
			t.Fatalf("request #%d=%s %s, want GET %s", calls, r.Method, r.URL, enclosure)
		}
		return response(200, nil, file)
	})}
	session, err := (yggreborn.Driver{}).Open(nil, []byte(stubConfig), client)
	if err != nil {
		t.Fatal(err)
	}
	results, err := session.Recent(t.Context())
	if err != nil || len(results) != 1 {
		t.Fatalf("list=%+v err=%v", results, err)
	}
	got, err := session.Fetch(t.Context(), results[0])
	if err != nil || string(got.File) != file || got.Magnet != "" || calls != 2 {
		t.Fatalf("fetch=%+v err=%v requests=%d", got, err, calls)
	}
}

func TestFetchRejectsUntrustedEnclosureWithoutRequest(t *testing.T) {
	client := &http.Client{Transport: transport(func(r *http.Request) *http.Response { t.Fatalf("unsafe request: %s", r.URL); return nil })}
	session, err := (yggreborn.Driver{}).Open(nil, []byte(stubConfig), client)
	if err != nil {
		t.Fatal(err)
	}
	_, err = session.Fetch(t.Context(), indexers.Release{TorrentURL: "https://cdn.yggreborn.org/download/fixture?passkey=fixture-key"})
	var failure *indexers.Error
	if !errors.As(err, &failure) || failure.Failure != indexers.InvalidResponse {
		t.Fatalf("err=%v, want invalid_response", err)
	}
}

func TestFetchRedirectDoesNotSendCredentialOrRefererToAnotherOrigin(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
		calls++
		if r.Referer() != "" {
			t.Fatalf("unsafe Referer %q", r.Referer())
		}
		switch calls {
		case 1:
			if r.URL.String() != enclosure {
				t.Fatalf("initial URL=%s", r.URL)
			}
			return response(302, http.Header{"Location": {"/download/another?passkey=fixture-key"}}, "")
		case 2:
			if r.URL.String() != "https://www.yggreborn.org/download/another?passkey=fixture-key" {
				t.Fatalf("same-origin URL=%s", r.URL)
			}
			return response(302, http.Header{"Location": {"https://third-party.example/file?passkey=fixture-key"}}, "")
		default:
			t.Fatalf("unsafe request: %s", r.URL)
			return nil
		}
	})}
	session, err := (yggreborn.Driver{}).Open(nil, []byte(stubConfig), client)
	if err != nil {
		t.Fatal(err)
	}
	_, err = session.Fetch(t.Context(), indexers.Release{TorrentURL: enclosure})
	if err == nil || calls != 2 {
		t.Fatalf("err=%v requests=%d, want failure after two same-origin requests", err, calls)
	}
}

func TestOpenRequiresPasskeyWithoutRequest(t *testing.T) {
	for _, raw := range []string{"", `{"passkey":"   "}`} {
		client := &http.Client{Transport: transport(func(*http.Request) *http.Response { t.Fatal("Open made a request"); return nil })}
		if _, err := (yggreborn.Driver{}).Open(nil, []byte(raw), client); err == nil {
			t.Fatalf("Open accepted %q", raw)
		}
	}
}
