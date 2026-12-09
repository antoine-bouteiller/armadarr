package knaben_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/knaben"
)

func TestList(t *testing.T) {
	synthetic, syntheticWant := loadList(t, "list.synthetic.json", "releases.golden.json")
	recorded, recordedWant := loadList(t, "list.recorded.json", "releases.recorded.golden.json")
	for _, tc := range []struct {
		name, request string
		query         indexers.Query
		fixture       string
		want          []indexers.Release
	}{
		{"series episode", `{"order_by":"date","order_direction":"desc","from":0,"size":100,"hide_unsafe":true,"search_type":"100%","search_field":"title","query":"Fixture Series S02E03","categories":[2000000,2001000,2002000,2003000,2004000,2005000,2006000,2007000,2008000,6000000,6001000,6002000,6003000,6004000,6008000]}`, indexers.Query{MediaKind: indexers.Series, Titles: []string{"Fixture Series", "Ignored"}, HasSeason: true, Season: 2, Episode: 3}, recorded, recordedWant},
		{"series season", `{"order_by":"date","order_direction":"desc","from":0,"size":100,"hide_unsafe":true,"search_type":"100%","search_field":"title","query":"Fixture Series S02","categories":[2000000,2001000,2002000,2003000,2004000,2005000,2006000,2007000,2008000,6000000,6001000,6002000,6003000,6004000,6008000]}`, indexers.Query{MediaKind: indexers.Series, Titles: []string{"Fixture Series"}, HasSeason: true, Season: 2}, synthetic, syntheticWant},
		{"movie", `{"order_by":"date","order_direction":"desc","from":0,"size":100,"hide_unsafe":true,"search_type":"100%","search_field":"title","query":"Big Buck Bunny","categories":[3000000,3001000,3002000,3003000,3004000,3005000,3006000,3007000,3008000]}`, indexers.Query{MediaKind: indexers.Movie, Titles: []string{"Big Buck Bunny"}}, recorded, recordedWant},
		{"movie year", `{"order_by":"date","order_direction":"desc","from":0,"size":100,"hide_unsafe":true,"search_type":"100%","search_field":"title","query":"Fixture Movie 2025","categories":[3000000,3001000,3002000,3003000,3004000,3005000,3006000,3007000,3008000]}`, indexers.Query{MediaKind: indexers.Movie, Titles: []string{"Fixture Movie"}, Year: 2025}, synthetic, syntheticWant},
		{"recent", `{"order_by":"date","order_direction":"desc","from":0,"size":100,"hide_unsafe":true,"categories":[3000000,3001000,3002000,3003000,3004000,3005000,3006000,3007000,3008000,2000000,2001000,2002000,2003000,2004000,2005000,2006000,2007000,2008000,6000000,6001000,6002000,6003000,6004000,6008000]}`, indexers.Query{}, recorded, recordedWant},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
				calls++
				if r.Method != http.MethodPost || r.URL.String() != "https://api.knaben.org/v1" || r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("request = %s %s, Content-Type %q", r.Method, r.URL, r.Header.Get("Content-Type"))
				}
				defer r.Body.Close()
				var got, expected map[string]any
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal([]byte(tc.request), &expected); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got, expected) {
					t.Errorf("request = %v, want %v", got, expected)
				}
				return response(http.StatusOK, "application/json", tc.fixture)
			})}
			session, err := (knaben.Driver{}).Open(nil, nil, client)
			if err != nil || calls != 0 {
				t.Fatalf("Open: err=%v, requests=%d", err, calls)
			}
			var got []indexers.Release
			if tc.query.MediaKind == "" {
				got, err = session.Recent(t.Context())
			} else {
				got, err = session.Search(t.Context(), tc.query)
			}
			if err != nil || calls != 1 || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("list = %+v, err=%v, requests=%d; want %+v from one request", got, err, calls, tc.want)
			}
		})
	}
}

func loadList(t *testing.T, fixture, golden string) (string, []indexers.Release) {
	t.Helper()
	root, err := os.OpenRoot("testdata")
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	body, err := root.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := root.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	var want []indexers.Release
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	return string(body), want
}

type transport func(*http.Request) *http.Response

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func response(status int, contentType, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {contentType}}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestRecentEmptyAndFailedLists(t *testing.T) {
	fixture, err := os.ReadFile("testdata/list.recorded.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   indexers.Failure
	}{
		{"empty list", http.StatusOK, `{"hits":[]}`, ""},
		{"missing container", http.StatusOK, strings.Replace(string(fixture), `"hits"`, `"unrelated"`, 1), indexers.InvalidResponse},
		{"challenge", http.StatusForbidden, "Challenge", indexers.Blocked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
				requests++
				if r.URL.String() != "https://api.knaben.org/v1" {
					t.Errorf("default request URL = %s", r.URL)
				}
				resp := response(tc.status, "application/json", tc.body)
				if tc.status == http.StatusForbidden {
					resp.Header.Set("Cf-Mitigated", "challenge")
				}
				return resp
			})}
			session, err := (knaben.Driver{}).Open(nil, nil, client)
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

func TestRecentIgnoresLimeTorrentsDownloadLinks(t *testing.T) {
	const magnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"
	const body = `{"hits":[
		{"title":"Fixture.Series.S02E03.MULTi  ","trackerId":"limetorrents.cc","link":"https://downloads.example/one.torrent","magnetUrl":"` + magnet + `"},
		{"title":"No magnet","trackerId":"limetorrents","link":"https://downloads.example/two.torrent"},
		{"title":"Invalid magnet","trackerId":"limetorrents","link":"https://downloads.example/three.torrent","magnetUrl":"magnet:?dn=MissingHash"},
		{"title":"Fixture.Movie.2025","trackerId":"other-tracker","link":"https://downloads.example/four.torrent"}
	]}`
	client := &http.Client{Transport: transport(func(*http.Request) *http.Response {
		return response(http.StatusOK, "application/json", body)
	})}
	session, err := (knaben.Driver{}).Open(nil, nil, client)
	if err != nil {
		t.Fatal(err)
	}
	got, err := session.Recent(t.Context())
	if err != nil || len(got) != 2 {
		t.Fatalf("Recent = %+v, err=%v; want the LimeTorrents magnet and other tracker file", got, err)
	}
	if got[0].Title != "Fixture.Series.S02E03.MULTi  " || got[0].Magnet != magnet || got[0].TorrentURL != "" {
		t.Errorf("LimeTorrents release = %+v, want unchanged title and magnet only", got[0])
	}
	if got[1].TorrentURL != "https://downloads.example/four.torrent" {
		t.Errorf("other tracker = %+v, want original torrent URL", got[1])
	}
}

func TestFetchMagnetOrFile(t *testing.T) {
	const source = "https://downloads.example/fixture.torrent"
	const magnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"
	const file = "d4:infod4:name7:fixtureee"
	requests := 0
	client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
		requests++
		if r.Method != http.MethodGet || r.URL.String() != source {
			t.Errorf("request = %s %s, want GET %s", r.Method, r.URL, source)
		}
		return response(http.StatusOK, "application/x-bittorrent", file)
	})}
	session, err := (knaben.Driver{}).Open(nil, nil, client)
	if err != nil {
		t.Fatal(err)
	}
	got, err := session.Fetch(t.Context(), indexers.Release{Magnet: magnet, TorrentURL: source})
	if err != nil || got.Magnet != magnet || len(got.File) != 0 || requests != 0 {
		t.Fatalf("Fetch with magnet = %+v, err=%v, requests=%d; want just magnet and no request", got, err, requests)
	}
	got, err = session.Fetch(t.Context(), indexers.Release{TorrentURL: source})
	if err != nil || got.Magnet != "" || string(got.File) != file || requests != 1 {
		t.Fatalf("Fetch with torrent URL = %+v, err=%v, requests=%d; want just file and one request", got, err, requests)
	}
}
