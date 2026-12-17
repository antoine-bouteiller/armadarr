package providers

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const (
	openSubtitlesAPI     = "https://api.opensubtitles.com/api/v1/"
	openSubtitlesApp     = `{"api_key":"dummy-key"}`
	openSubtitlesAccount = `{"api_key":"dummy-key","username":"dummy-user","password":"dummy-password"}`
)

func openSubtitlesFixtureSession(t *testing.T, settings, credentials string, client *http.Client) Session {
	t.Helper()
	session, err := (OpenSubtitlesDriver{}).Open([]byte(settings), []byte(credentials), client)
	must(t, err)
	return session
}

func openSubtitlesResponse(req *http.Request, status int, body string) *http.Response {
	return &http.Response{
		Request: req, StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header),
	}
}

func TestOpenSubtitlesSearchUsesAppKeyAndInnerFileID(t *testing.T) {
	const result = `{"data":[
		{"id":"89","attributes":{"language":"en","moviehash_match":true,"feature_details":{"imdb_id":133093},"files":[{"file_id":40},{"file_id":41}]}},
		{"id":"90","attributes":{"language":"EN","moviehash_match":true,"feature_details":{"imdb_id":133093},"files":[{"file_id":42}],"release":"Dummy.Movie.1999.720p.TEST","foreign_parts_only":true,"hearing_impaired":true}},
		{"id":"91","attributes":{"language":"en","nb_cd":2,"feature_details":{"imdb_id":133093},"files":[{"file_id":43}],"files":[{"file_id":43}]}},
		{"id":"92","attributes":{"language":"en","feature_details":{"imdb_id":133093},"files":[{"file_id":44,"cd_number":2}]}},
		{"id":"93","attributes":{"language":"en","feature_details":{"imdb_id":123456},"files":[{"file_id":45}]}},
		{"id":"94","attributes":{"language":"en","feature_details":{"imdb_id":133093},"files":[{}]}}
	]}`
	var requests []string
	client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		requests = append(requests, req.URL.String())
		if req.Method != http.MethodGet || req.Header.Get("Api-Key") != "dummy-key" || req.UserAgent() != "Armadarr" || req.Header.Get("Authorization") != "" {
			t.Error("search did not use only the application identity")
		}
		return openSubtitlesResponse(req, 200, result), nil
	})}
	query := movieWant
	query.MovieHash = "000000000002001A"
	for _, wantHash := range []bool{false, true} {
		settings := `{"use_hash":false}`
		if wantHash {
			settings = `{"use_hash":true}`
		}
		session := openSubtitlesFixtureSession(t, settings, openSubtitlesAccount, client)
		found, err := session.Search(t.Context(), query)
		must(t, err)
		if len(found) != 1 || found[0].ID != "42" || found[0].Language != "en" || found[0].ReleaseName != "Dummy.Movie.1999.720p.TEST" ||
			!found[0].Forced || !found[0].HearingImpaired || found[0].HashMatch != wantHash {
			t.Fatalf("use_hash=%v candidates = %+v", wantHash, found)
		}
	}
	if !slices.Equal(requests, []string{
		openSubtitlesAPI + "subtitles?imdb_id=133093&languages=en",
		openSubtitlesAPI + "subtitles?imdb_id=133093&languages=en&moviehash=000000000002001a",
	}) {
		t.Fatalf("search requests = %v", requests)
	}
}

func TestOpenSubtitlesSearchRequiresCatalogIdentity(t *testing.T) {
	for _, tc := range []struct {
		name  string
		query Query
		url   string
		body  string
		want  string
	}{
		{
			name: "TMDB movie needs matching year", query: Query{MediaKind: Movie, TMDBID: 841, Year: 1984, Language: "en", MovieHash: "0000000000020010"},
			url: "subtitles?languages=en&moviehash=0000000000020010&tmdb_id=841", want: "12",
			body: `{"data":[
				{"attributes":{"language":"en","moviehash_match":true,"feature_details":{"tmdb_id":841,"year":2010},"files":[{"file_id":11}]}},
				{"attributes":{"language":"en","feature_details":{"tmdb_id":841,"year":1984},"files":[{"file_id":12}]}}
			]}`,
		},
		{
			name: "IMDb episode uses parent not episode ID", query: Query{MediaKind: Episode, IMDbID: "tt0436992", TMDBID: 19885, Season: 1, Episode: 1, Language: "en"},
			url: "subtitles?episode_number=1&languages=en&parent_imdb_id=436992&season_number=1", want: "22",
			body: `{"data":[
				{"attributes":{"language":"en","feature_details":{"imdb_id":436992,"season_number":1,"episode_number":1},"files":[{"file_id":21}]}},
				{"attributes":{"language":"en","feature_details":{"parent_imdb_id":436992,"season_number":1,"episode_number":1},"files":[{"file_id":22}]}}
			]}`,
		},
		{
			name: "TMDB episode verifies parent and both coordinates", query: Query{MediaKind: Episode, TMDBID: 19885, TVDBID: 999, Season: 1, Episode: 2, Language: "en"},
			url: "subtitles?episode_number=2&languages=en&parent_tmdb_id=19885&season_number=1", want: "35",
			body: `{"data":[
				{"attributes":{"language":"en","moviehash_match":true,"feature_details":{"parent_tmdb_id":19885,"season_number":1,"episode_number":1},"files":[{"file_id":31}]}},
				{"attributes":{"language":"en","moviehash_match":true,"feature_details":{"parent_tmdb_id":19885,"season_number":2,"episode_number":2},"files":[{"file_id":32}]}},
				{"attributes":{"language":"en","feature_details":{"parent_tmdb_id":12345,"season_number":1,"episode_number":2},"files":[{"file_id":33}]}},
				{"attributes":{"language":"en","feature_details":{"parent_tmdb_id":19885,"episode_number":2},"files":[{"file_id":34}]}},
				{"attributes":{"language":"en","feature_details":{"parent_tmdb_id":19885,"season_number":1,"episode_number":2},"files":[{"file_id":35}]}}
			]}`,
		},
		{name: "TMDB movie unknown year", query: Query{MediaKind: Movie, TMDBID: 841, Language: "en"}},
		{name: "no usable ID", query: Query{MediaKind: Movie, IMDbID: "tt000", Language: "en"}},
		{
			name: "special retains season zero", query: Query{MediaKind: Episode, IMDbID: "tt0436992", Season: 0, Episode: 1, Language: "en"},
			url: "subtitles?episode_number=1&languages=en&parent_imdb_id=436992&season_number=0", want: "42",
			body: `{"data":[{"attributes":{"language":"en","feature_details":{"parent_imdb_id":436992,"season_number":0,"episode_number":1},"files":[{"file_id":42}]}}]}`,
		},
		{name: "unqualified language", query: Query{MediaKind: Movie, IMDbID: "tt0133093", Language: "fr"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests int
			client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
				requests++
				if tc.url == "" || req.URL.String() != openSubtitlesAPI+tc.url {
					t.Fatalf("unexpected search request %s", req.URL)
				}
				return openSubtitlesResponse(req, 200, tc.body), nil
			})}
			session := openSubtitlesFixtureSession(t, `{"use_hash":true}`, openSubtitlesApp, client)
			found, err := session.Search(t.Context(), tc.query)
			must(t, err)
			if tc.want == "" {
				if len(found) != 0 || requests != 0 {
					t.Fatalf("ineligible query: got %d candidates and %d requests", len(found), requests)
				}
			} else if len(found) != 1 || found[0].ID != tc.want || requests != 1 {
				t.Fatalf("candidates = %+v in %d requests, want only %s", found, requests, tc.want)
			}
		})
	}
}

func TestOpenSubtitlesInvalidConfigNeverRequests(t *testing.T) {
	client := &http.Client{Transport: fixtureTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("opening configuration made a request")
		return nil, nil
	})}
	for _, tc := range []struct{ settings, credentials string }{
		{`{"use_hash":null}`, openSubtitlesApp},
		{`{}`, `{}`},
		{`{}`, `{"api_key":"dummy-key","username":"dummy-user"}`},
		{`{}`, `{"api_key":"dummy-key","passwrod":"dummy-password"}`},
	} {
		if _, err := (OpenSubtitlesDriver{}).Open([]byte(tc.settings), []byte(tc.credentials), client); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid configuration yielded %v", err)
		}
	}
}
