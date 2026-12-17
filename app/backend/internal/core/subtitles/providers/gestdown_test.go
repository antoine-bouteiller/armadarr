package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/byparr"
)

const (
	gestdownOrigin  = "https://api.subvault.tv"
	gestdownShows   = `{"shows":[{"id":"other-show","tvDbId":99},{"id":"right-show","tvDbId":42}]}`
	gestdownMatches = `{"matchingSubtitles":[
		{"subtitleId":"unfinished","completed":false,"language":"English","downloadUri":"/subtitles/download/unfinished"},
		{"subtitleId":"first-id","completed":true,"language":"English","downloadUri":"/subtitles/download/first-locator"},
		{"subtitleId":"second-id","completed":true,"language":"ENGLISH","hearingImpaired":true,"version":"BluRay REWARD, OTHER","downloadUri":"/subtitles/download/second-locator"},
		{"subtitleId":"wrong-language","completed":true,"language":"French","downloadUri":"/subtitles/download/wrong-language"}
	]}`
)

type gestdownStep struct {
	path    string
	status  int
	body    string
	header  http.Header
	refusal error
}

func gestdownReplay(t *testing.T, steps ...gestdownStep) *http.Client {
	t.Helper()
	var next int
	t.Cleanup(func() {
		if next != len(steps) {
			t.Errorf("used %d of %d replay steps", next, len(steps))
		}
	})
	return &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		if next >= len(steps) {
			t.Errorf("unexpected request: %s %s", req.Method, req.URL)
			return nil, fmt.Errorf("unexpected replay request")
		}
		step := steps[next]
		next++
		if req.Method != http.MethodGet || req.URL.String() != gestdownOrigin+step.path {
			t.Errorf("request %d: %s %s, want GET %s", next, req.Method, req.URL, step.path)
			return nil, fmt.Errorf("wrong replay request")
		}
		if req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
			t.Error("anonymous lookup carried credentials")
		}
		if step.refusal != nil {
			return nil, step.refusal
		}
		return &http.Response{Request: req, StatusCode: step.status, Header: step.header, Body: io.NopCloser(strings.NewReader(step.body)), ContentLength: -1}, nil
	})}
}

func gestdownWant() Query {
	return Query{MediaKind: Episode, TVDBID: 42, Season: 0, Episode: 3, Language: "en", MovieHash: "0123456789abcdef"}
}

func TestGestdownBindsDownloadLocatorAndBlocklistIdentity(t *testing.T) {
	store, pool, _ := openStore(t)
	client := gestdownReplay(t,
		gestdownStep{path: "/shows/external/tvdb/42", status: 200, body: gestdownShows},
		gestdownStep{path: "/subtitles/get/right-show/0/3/English", status: 200, body: gestdownMatches},
		gestdownStep{path: "/subtitles/download/second-locator", status: 200, body: validSRT},
	)
	domain := New(store, []Driver{GestdownDriver{}}, Clients{Direct: client})
	account := createAccount(t, domain, Gestdown, "Subvault", 1, false)
	got, err := domain.Candidates(t.Context(), gestdownWant())
	must(t, err)
	want := []Candidate{
		{ProviderID: account.ID, Kind: Gestdown, ID: "first-id", Language: "en", DownloadURI: "/subtitles/download/first-locator"},
		{ProviderID: account.ID, Kind: Gestdown, ID: "second-id", Language: "en", HearingImpaired: true, ReleaseName: "BluRay REWARD, OTHER", DownloadURI: "/subtitles/download/second-locator"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("candidates = %+v, want %+v", got, want)
	}
	body, attempted, err := domain.Download(t.Context(), got[1])
	if string(body) != validSRT || !attempted || err != nil {
		t.Fatalf("selected download = %q, %v, %v", body, attempted, err)
	}
	_, err = pool.Exec(t.Context(), `INSERT INTO quality_profiles (media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
		VALUES ('movie','HD',true,'[]','DVD',0,0,0,'hd');
		INSERT INTO movies (tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
		VALUES (1,'Example','example','','fr','en','/movies/1','released',1,now());
		INSERT INTO subtitle_blocklist (provider, provider_subtitle_id, movie_id, language, title, blocked_at)
		VALUES ('gestdown', 'second-id', 1, 'en', 'Example', now())`)
	must(t, err)
	if _, attempted, err := domain.Download(t.Context(), got[1]); attempted || err != nil {
		t.Fatalf("blocklisted ID download = %v, %v", attempted, err)
	}
	if rows := callResults(t, pool, account.ID); !slices.Equal(rows, []string{"automatic_search:", "download:"}) {
		t.Fatalf("logical call rows = %v", rows)
	}
}

func TestGestdownValidatesConfigurationOffline(t *testing.T) {
	client := gestdownReplay(t)
	for _, config := range []struct{ settings, secrets string }{
		{`null`, ""}, {`[]`, ""}, {`{"use_hash":false}`, ""}, {`{`, ""}, {`{}`, `{"username":"fixture"}`},
	} {
		if _, err := (GestdownDriver{}).Open([]byte(config.settings), []byte(config.secrets), client); err == nil {
			t.Errorf("accepted invalid settings/secrets: %+v", config)
		}
	}
	if _, err := (GestdownDriver{}).Open([]byte(`{}`), nil, nil); err == nil {
		t.Error("accepted a missing client")
	}
	_, err := (GestdownDriver{}).Open([]byte(` { } `), nil, client)
	must(t, err)
}

func TestGestdownSavedAccountTestOnlyChecksShowMetadata(t *testing.T) {
	store, pool, _ := openStore(t)
	client := gestdownReplay(t,
		gestdownStep{path: "/shows/external/tvdb/81189", status: 200, body: `{"shows":[{"id":"probe-show","tvDbId":81189}]}`},
		gestdownStep{path: "/shows/external/tvdb/81189", status: 200, body: `{"shows":[]}`},
	)
	domain := New(store, []Driver{GestdownDriver{}}, Clients{Direct: client})
	account, err := domain.Create(t.Context(), Gestdown, Change{Name: new("Subvault"), Priority: new(int32(1))})
	must(t, err)
	if account.HasCredentials || account.Enabled {
		t.Fatalf("unexpected account configuration: %+v", account)
	}
	for _, failure := range []Failure{"", InvalidResponse} {
		outcome, err := domain.Test(t.Context(), account.ID)
		if err != nil || !outcome.Attempted || outcome.Failure != failure {
			t.Fatalf("saved test = %+v, %v; want attempted and failure %q", outcome, err, failure)
		}
	}
	if rows := callResults(t, pool, account.ID); !slices.Equal(rows, []string{"test:", "test:invalid_response"}) {
		t.Fatalf("saved Test call rows = %v", rows)
	}
}

func TestUnregisteredGestdownIsUnavailableOnlyForEligibleQueries(t *testing.T) {
	store, _, _ := openStore(t)
	domain := New(store, nil, Clients{})
	createAccount(t, domain, Gestdown, "Subvault", 1, false)
	want := gestdownWant()
	unsupported := want
	unsupported.Language = "fr"
	if got, err := domain.Candidates(t.Context(), unsupported); err != nil || len(got) != 0 {
		t.Fatalf("unsupported search = %v, %v; want no candidates", got, err)
	}
	if _, err := domain.Candidates(t.Context(), want); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("eligible search = %v; want unavailable", err)
	}
}

func TestGestdownSkipsIneligibleSearchesAndAcceptsMissingShow(t *testing.T) {
	store, pool, _ := openStore(t)
	client := gestdownReplay(t, gestdownStep{path: "/shows/external/tvdb/42", status: 404})
	domain := New(store, []Driver{GestdownDriver{}}, Clients{Direct: client})
	account := createAccount(t, domain, Gestdown, "Subvault", 1, false)
	want := gestdownWant()
	ineligible := []Query{want, want, want, want}
	ineligible[0].MediaKind = Movie
	ineligible[1].TVDBID = 0
	ineligible[2].Language = "fr"
	ineligible[3].Forced = true
	for _, query := range append(ineligible, want) {
		if candidates, err := domain.Candidates(t.Context(), query); err != nil || len(candidates) != 0 {
			t.Fatalf("query %+v returned %v, %v", query, candidates, err)
		}
	}
	if rows := callResults(t, pool, account.ID); !slices.Equal(rows, []string{"automatic_search:"}) {
		t.Fatalf("only eligible lookup should record a call: %v", rows)
	}
}

func TestGestdownSecondLookupControlsPartialResults(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		body    string
		failure string
	}{
		{name: "not found", status: 404},
		{name: "empty", status: 200, body: `{"matchingSubtitles":[]}`},
		{name: "invalid JSON", status: 200, body: `{"matchingSubtitles":[}`, failure: "invalid_response"},
		{name: "locked", status: 423, failure: "rate_limited"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, pool, _ := openStore(t)
			client := gestdownReplay(t,
				gestdownStep{path: "/shows/external/tvdb/42", status: 200, body: `{"shows":[{"id":"one","tvDbId":42},{"id":"two","tvDbId":42}]}`},
				gestdownStep{path: "/subtitles/get/one/0/3/English", status: 200, body: `{"matchingSubtitles":[{"subtitleId":"partial","completed":true,"language":"English","downloadUri":"/subtitles/download/partial"}]}`},
				gestdownStep{path: "/subtitles/get/two/0/3/English", status: tc.status, body: tc.body, header: http.Header{"Retry-After": {"3600"}}},
			)
			alternate := fixtureDriver{kind: OpenSubtitlesCom, open: func(_, _ json.RawMessage, client *http.Client) (Session, error) {
				return fixtureSession{search: func(ctx context.Context, _ Query) ([]Candidate, error) {
					return []Candidate{{ID: "available", Language: "en"}}, request(ctx, client, "alternate")
				}}, nil
			}}
			direct := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) { return response(req), nil })}
			domain := New(store, []Driver{GestdownDriver{}, alternate}, Clients{Direct: direct, Solving: client})
			account := createAccount(t, domain, Gestdown, "Subvault", 1, false)
			other := createAccount(t, domain, OpenSubtitlesCom, "Alternate", 2, false)
			want := gestdownWant()
			want.IMDbID = "tt0133093"
			found, err := domain.Candidates(t.Context(), want)
			must(t, err)
			if tc.failure == "" {
				if len(found) != 2 || found[0].ProviderID != account.ID || found[0].ID != "partial" {
					t.Fatalf("missing result from first lookup: %v", found)
				}
				found = found[1:]
			}
			if len(found) != 1 || found[0].ProviderID != other.ID || found[0].ID != "available" {
				t.Fatalf("want only unaffected account after removing eligible partial results: %v", found)
			}
			if rows := callResults(t, pool, account.ID); !slices.Equal(rows, []string{"automatic_search:" + tc.failure}) {
				t.Fatalf("logical search rows = %v", rows)
			}
			if tc.status == 423 {
				later := domain.now().Add(59 * time.Minute)
				domain.now = func() time.Time { return later }
				found, err := domain.Candidates(t.Context(), want)
				if err != nil || len(found) != 1 || found[0].ProviderID != other.ID {
					t.Fatalf("at 59 minutes only the unaffected account should search: %v, %v", found, err)
				}
				if rows := callResults(t, pool, account.ID); len(rows) != 1 {
					t.Fatalf("Retry-After skip wrote a call: %v", rows)
				}
			}
		})
	}
}

func TestGestdownRejectedBodiesDoNotAdvanceOrResetHealth(t *testing.T) {
	store, pool, _ := openStore(t)
	const prefix = "1\n00:00:01,000 --> 00:00:02,000\n"
	exactlyLimit := prefix + "é" + strings.Repeat("x", MaxSubtitleBytes-len(prefix)-len("é")-1) + "\n"
	oversize := exactlyLimit[:len(exactlyLimit)-1] + "y\n"
	bodies := []string{"<html>Not a subtitle</html>", validSRT + "2\nbroken\nText\n", prefix + "\xff\n", oversize}
	const path = "/subtitles/download/chosen"
	steps := []gestdownStep{{path: "/shows/external/tvdb/42", status: 503}}
	for _, body := range bodies {
		steps = append(steps, gestdownStep{path: path, status: 200, body: body})
	}
	steps = append(steps, gestdownStep{path: "/shows/external/tvdb/42", status: 423}, gestdownStep{path: path, status: 200, body: exactlyLimit})
	domain := New(store, []Driver{GestdownDriver{}}, Clients{Direct: gestdownReplay(t, steps...)})
	account := createAccount(t, domain, Gestdown, "Subvault", 1, false)
	candidate := Candidate{ProviderID: account.ID, Kind: Gestdown, ID: "chosen", DownloadURI: path}
	want := gestdownWant()
	want.Interactive = true
	_, err := domain.Candidates(t.Context(), want)
	must(t, err)
	for idx := range bodies {
		var failure *Error
		if body, attempted, err := domain.Download(t.Context(), candidate); !attempted || len(body) != 0 || !errors.As(err, &failure) || failure.Failure != InvalidResponse {
			t.Fatalf("body %d returned %d bytes, attempted=%v, err=%v", idx, len(body), attempted, err)
		}
		if got := issueList(t, pool); len(got) != 0 {
			t.Fatalf("body %d advanced health streak: %v", idx, got)
		}
	}
	_, err = domain.Candidates(t.Context(), want)
	must(t, err)
	if got := issueList(t, pool); len(got) != 1 || got[0].Reason != "subtitle_provider_failing" {
		t.Fatalf("second account failure did not open an issue: %v", got)
	}
	if body, attempted, err := domain.Download(t.Context(), candidate); !attempted || string(body) != exactlyLimit || err != nil {
		t.Fatalf("exactly 2 MiB returned %d bytes, attempted=%v, err=%v", len(body), attempted, err)
	}
	wantRows := []string{"interactive_search:unreachable", "download:invalid_response", "download:invalid_response", "download:invalid_response", "download:invalid_response", "interactive_search:rate_limited", "download:"}
	if got := callResults(t, pool, account.ID); !slices.Equal(got, wantRows) {
		t.Fatalf("logical call rows = %v, want %v", got, wantRows)
	}
}

type gestdownRefusal struct{}

func (gestdownRefusal) Error() string      { return "transport refusal with private upstream data" }
func (gestdownRefusal) Unwrap() error      { return byparr.ErrBlocked }
func (gestdownRefusal) RetryAfter() string { return "900" }

func TestGestdownTransportRefusalFailsWithoutRetry(t *testing.T) {
	store, pool, _ := openStore(t)
	client := gestdownReplay(t, gestdownStep{path: "/shows/external/tvdb/81189", refusal: gestdownRefusal{}})
	domain := New(store, []Driver{GestdownDriver{}}, Clients{Direct: client})
	account := createAccount(t, domain, Gestdown, "Subvault", 1, false)
	outcome, err := domain.Test(t.Context(), account.ID)
	if err != nil || !outcome.Attempted || outcome.Failure != Blocked {
		t.Fatalf("refusal outcome = %+v, %v", outcome, err)
	}
	if rows := callResults(t, pool, account.ID); !slices.Equal(rows, []string{"test:blocked"}) {
		t.Fatalf("refusal recorded as %v", rows)
	}
	later := domain.now().Add(14 * time.Minute)
	domain.now = func() time.Time { return later }
	_, err = domain.Candidates(t.Context(), gestdownWant())
	must(t, err)
	if rows := callResults(t, pool, account.ID); len(rows) != 1 {
		t.Fatalf("transport Retry-After skip wrote a call: %v", rows)
	}
}

func TestGestdownRestrictsDownloadPathsAndRedirects(t *testing.T) {
	const path = "/subtitles/download/selected?private=locator"
	client := gestdownReplay(t,
		gestdownStep{path: path, status: 302, header: http.Header{"Location": {"/subtitles/download/same-origin"}}},
		gestdownStep{path: "/subtitles/download/same-origin", status: 200, body: validSRT},
		gestdownStep{path: path, status: 302, header: http.Header{"Location": {"https://unqualified.invalid/content?private=target"}}},
		gestdownStep{path: path, status: 302, header: http.Header{"Location": {"http://api.subvault.tv/content"}}},
	)
	session, err := (GestdownDriver{}).Open([]byte(`{}`), nil, client)
	must(t, err)
	for _, locator := range []string{"https://api.subvault.tv/download", "//unqualified.invalid/content", "/%2Funqualified.invalid/content"} {
		_, err := session.Download(t.Context(), Candidate{DownloadURI: locator})
		if got := safeFailure(err); got == nil || got.Failure != InvalidResponse {
			t.Fatalf("unqualified path returned %v", err)
		}
	}
	candidate := Candidate{DownloadURI: path}
	if body, err := session.Download(t.Context(), candidate); string(body) != validSRT || err != nil {
		t.Fatalf("same-origin redirect returned %q, %v", body, err)
	}
	for range 2 {
		_, err := session.Download(t.Context(), candidate)
		if got := safeFailure(err); got == nil || got.Failure != InvalidResponse || strings.Contains(err.Error(), "private=") {
			t.Fatalf("unqualified redirect returned %v", err)
		}
	}
}
