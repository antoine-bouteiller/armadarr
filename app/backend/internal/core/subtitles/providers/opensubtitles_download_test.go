package providers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

const openSubtitlesContent = "https://www.opensubtitles.com/dummy-link?signature=dummy-signature"

func TestOpenSubtitlesAnonymousDownloadSeparatesAPIAndContent(t *testing.T) {
	var hops int
	jar, err := cookiejar.New(nil)
	must(t, err)
	for _, target := range []string{openSubtitlesAPI + "download", openSubtitlesContent} {
		address, err := url.Parse(target)
		must(t, err)
		jar.SetCookies(address, []*http.Cookie{{Name: "account", Value: "dummy-cookie", Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode}})
	}
	client := &http.Client{Jar: jar, Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		hops++
		if req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
			t.Error("anonymous download sent account data")
		}
		switch hops {
		case 1:
			if req.URL.String() != openSubtitlesAPI+"download" || req.Method != http.MethodPost || req.Header.Get("Api-Key") != "dummy-key" || req.UserAgent() != "Armadarr" {
				t.Fatal("unexpected download API request")
			}
			var fields map[string]any
			must(t, json.NewDecoder(req.Body).Decode(&fields))
			if len(fields) != 2 || fields["file_id"] != float64(42) || fields["sub_format"] != "srt" {
				t.Fatalf("download fields = %v", fields)
			}
			return openSubtitlesResponse(req, 200, `{"link":"`+openSubtitlesContent+`","remaining":0,"reset_time_utc":"2099-01-01T00:00:00Z"}`), nil
		case 2:
			if req.URL.String() != openSubtitlesContent || req.Method != http.MethodGet || req.Header.Get("Api-Key") != "" || req.Header.Get("Referer") != "" {
				t.Fatal("signed fetch was not an isolated content GET")
			}
			return openSubtitlesResponse(req, 200, validSRT), nil
		default:
			t.Fatal("unexpected additional download hop")
		}
		return nil, nil
	})}
	session := openSubtitlesFixtureSession(t, `{}`, openSubtitlesApp, client)
	data, err := session.Download(t.Context(), Candidate{ID: "42"})
	must(t, err)
	if string(data) != validSRT || hops != 2 {
		t.Fatalf("download returned %d bytes in %d hops", len(data), hops)
	}
}

func TestOpenSubtitlesDownloadDoesNotFollowUnqualifiedHops(t *testing.T) {
	for _, tc := range []struct {
		name, link, redirect string
		wantHops             int
	}{
		{name: "unqualified signed origin", link: "https://unqualified.invalid/dummy-link", wantHops: 1},
		{name: "unqualified port", link: "https://www.opensubtitles.com:8123/dummy-link", wantHops: 1},
		{name: "content redirect", link: openSubtitlesContent, redirect: "https://unqualified.invalid/redirect", wantHops: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hops int
			client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
				hops++
				switch req.URL.String() {
				case openSubtitlesAPI + "download":
					return openSubtitlesResponse(req, 200, `{"link":"`+tc.link+`"}`), nil
				case openSubtitlesContent:
					res := openSubtitlesResponse(req, http.StatusFound, "")
					res.Header.Set("Location", tc.redirect)
					return res, nil
				default:
					t.Fatalf("unqualified target got a request: %s", req.URL)
					return nil, nil
				}
			})}
			session := openSubtitlesFixtureSession(t, `{}`, openSubtitlesApp, client)
			_, err := session.Download(t.Context(), Candidate{ID: "42"})
			if failure := safeFailure(err); failure == nil || failure.Failure != InvalidResponse || hops != tc.wantHops {
				t.Fatalf("download returned %v in %d hops", err, hops)
			}
		})
	}
}

func TestOpenSubtitlesSavedAccountDownloadsWithIsolatedContent(t *testing.T) {
	store, pool, _ := openStore(t)
	ctx := t.Context()
	const searchURL = openSubtitlesAPI + "subtitles?imdb_id=133093&languages=en"
	credentials := Credentials{APIKey: "dummy-key", Username: "dummy-user", Password: "dummy-password"}
	jar, err := cookiejar.New(nil)
	must(t, err)
	content, err := url.Parse(openSubtitlesContent)
	must(t, err)
	jar.SetCookies(content, []*http.Cookie{{Name: "account", Value: "dummy-cookie", Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode}})
	var hops []string
	client := &http.Client{Jar: jar, Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		hops = append(hops, req.URL.String())
		if req.URL.Host == "api.opensubtitles.com" && (req.Header.Get("Api-Key") != credentials.APIKey || req.UserAgent() != "Armadarr") {
			t.Error("missing application identity")
		}
		switch req.URL.String() {
		case searchURL:
			if req.Header.Get("Authorization") != "" {
				t.Error("search used a bearer token")
			}
			return openSubtitlesResponse(req, 200, `{"data":[{"attributes":{"language":"en","feature_details":{"imdb_id":133093},"files":[{"file_id":42}]}}]}`), nil
		case openSubtitlesAPI + "login":
			var login map[string]string
			must(t, json.NewDecoder(req.Body).Decode(&login))
			if req.Method != http.MethodPost || req.Header.Get("Authorization") != "" || len(login) != 2 ||
				login["username"] != credentials.Username || login["password"] != credentials.Password {
				t.Fatal("login did not submit only the saved credentials")
			}
			return openSubtitlesResponse(req, 200, `{"token":"dummy-token","user":{"user_id":77},"base_url":"unqualified.invalid"}`), nil
		case openSubtitlesAPI + "download":
			var fields map[string]any
			must(t, json.NewDecoder(req.Body).Decode(&fields))
			if req.Method != http.MethodPost || req.Header.Get("Authorization") != "Bearer dummy-token" ||
				len(fields) != 2 || fields["file_id"] != float64(42) || fields["sub_format"] != "srt" {
				t.Fatal("unexpected authenticated download POST")
			}
			return openSubtitlesResponse(req, 200, `{"link":"`+openSubtitlesContent+`"}`), nil
		case openSubtitlesContent:
			if req.Method != http.MethodGet || req.Body != nil || req.Header.Get("Api-Key") != "" || req.Header.Get("Authorization") != "" ||
				req.Header.Get("Cookie") != "" || req.Header.Get("Referer") != "" {
				t.Fatal("signed fetch was not an isolated content GET")
			}
			return openSubtitlesResponse(req, 200, validSRT), nil
		default:
			t.Error("unexpected request target")
			return nil, errors.New("unexpected request")
		}
	})}
	domain := New(store, []Driver{OpenSubtitlesDriver{}}, Clients{Direct: client})
	account, err := domain.Create(ctx, OpenSubtitlesCom, Change{Name: new("Movies"), Priority: new(int32(1)), Enabled: new(true), Credentials: &credentials})
	must(t, err)
	candidates, err := domain.Candidates(ctx, movieWant)
	must(t, err)
	if len(candidates) != 1 || candidates[0].ProviderID != account.ID {
		t.Fatalf("expected a candidate bound to the saved account, got %+v", candidates)
	}
	data, attempted, err := domain.Download(ctx, candidates[0])
	if err != nil || !attempted || string(data) != validSRT {
		t.Fatalf("download: attempted=%t, %d bytes, error=%v", attempted, len(data), err)
	}
	if !slices.Equal(hops, []string{searchURL, openSubtitlesAPI + "login", openSubtitlesAPI + "download", openSubtitlesContent}) {
		t.Fatalf("unexpected download hops: %v", hops)
	}
	if got := callResults(t, pool, account.ID); !slices.Equal(got, []string{"automatic_search:", "auth:", "download:"}) {
		t.Fatalf("call rows = %v", got)
	}
}

func TestOpenSubtitlesDownloadOnlyRefreshesBearerAPI401(t *testing.T) {
	for _, tc := range []struct {
		name          string
		login, post   []int
		contentStatus int
		failure       Failure
	}{
		{name: "stale bearer", login: []int{200, 200}, post: []int{401, 200}, contentStatus: 200},
		{name: "second API 401", login: []int{200, 200}, post: []int{401, 401}, failure: Unauthorized},
		{name: "login 401", login: []int{401}, failure: Unauthorized},
		{name: "refresh login 401", login: []int{200, 401}, post: []int{401}, failure: Unauthorized},
		{name: "API 403", login: []int{200}, post: []int{403}, failure: Unauthorized},
		{name: "API redirect", login: []int{200}, post: []int{307}, failure: InvalidResponse},
		{name: "content 401", login: []int{200}, post: []int{200}, contentStatus: 401, failure: InvalidResponse},
		{name: "signed link expired", login: []int{200}, post: []int{200}, contentStatus: 410, failure: Unreachable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logins, posts, fetches int
			tokens := []string{"dummy-initial", "dummy-refresh"}
			client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
				switch req.URL.String() {
				case openSubtitlesAPI + "login":
					if logins >= len(tc.login) {
						t.Fatal("unexpected login")
					}
					res := openSubtitlesResponse(req, tc.login[logins], `{"token":"`+tokens[logins]+`","user":{"user_id":77}}`)
					logins++
					return res, nil
				case openSubtitlesAPI + "download":
					if posts >= len(tc.post) || logins == 0 || req.Header.Get("Authorization") != "Bearer "+tokens[logins-1] {
						t.Fatal("unexpected download POST or bearer")
					}
					res := openSubtitlesResponse(req, tc.post[posts], `{"link":"`+openSubtitlesContent+`"}`)
					res.Header.Set("Location", "https://unqualified.invalid/redirect")
					posts++
					return res, nil
				case openSubtitlesContent:
					if tc.contentStatus == 0 || fetches != 0 {
						t.Fatal("unexpected signed content fetch")
					}
					fetches++
					return openSubtitlesResponse(req, tc.contentStatus, validSRT), nil
				default:
					t.Fatal("unexpected request target")
					return nil, nil
				}
			})}
			session := openSubtitlesFixtureSession(t, `{}`, openSubtitlesAccount, client)
			data, err := session.Download(t.Context(), Candidate{ID: "42"})
			if tc.failure == "" {
				if err != nil || string(data) != validSRT {
					t.Fatalf("expected successful content fetch, got %d bytes and %v", len(data), err)
				}
			} else if failure := safeFailure(err); failure == nil || failure.Failure != tc.failure || len(data) != 0 {
				t.Fatalf("download returned %d bytes, %v; want %q", len(data), err, tc.failure)
			}
			if logins != len(tc.login) || posts != len(tc.post) || (fetches == 1) != (tc.contentStatus != 0) {
				t.Fatalf("unexpected counts: login=%d, download POST=%d, content GET=%d", logins, posts, fetches)
			}
		})
	}
}

func TestOpenSubtitlesPayloadLimitAndEncoding(t *testing.T) {
	const first, last = "1\n00:00:01,000 --> 00:00:02,000\n", "é\n\n"
	atLimit := first + strings.Repeat("x", MaxSubtitleBytes-len(first)-len(last)) + last
	if len(atLimit) != MaxSubtitleBytes {
		t.Fatalf("fixture is %d bytes, expected %d", len(atLimit), MaxSubtitleBytes)
	}
	for _, tc := range []struct {
		name, body, encoding string
		wantPayloadError     bool
	}{
		{name: "exact limit accepted", body: atLimit},
		{name: "stream over limit rejected", body: atLimit + "x", wantPayloadError: true},
		{name: "invalid UTF-8 rejected", body: "\xff", wantPayloadError: true},
		{name: "unqualified encoding rejected", body: validSRT, encoding: "gzip", wantPayloadError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
				switch req.URL.String() {
				case openSubtitlesAPI + "download":
					return openSubtitlesResponse(req, 200, `{"link":"`+openSubtitlesContent+`"}`), nil
				case openSubtitlesContent:
					if req.Header.Get("Accept-Encoding") != "identity" {
						t.Fatal("content fetch allowed transparent decompressing")
					}
					res := openSubtitlesResponse(req, 200, tc.body)
					res.ContentLength = -1
					res.Header.Set("Content-Encoding", tc.encoding)
					return res, nil
				default:
					t.Fatalf("unexpected test hop: %s", req.URL)
					return nil, nil
				}
			})}
			session := openSubtitlesFixtureSession(t, `{}`, openSubtitlesApp, client)
			data, err := session.Download(t.Context(), Candidate{ID: "42"})
			if tc.wantPayloadError {
				var payload *PayloadError
				if !errors.As(err, &payload) || len(data) != 0 {
					t.Fatalf("download returned %d bytes, %v; want payload rejection", len(data), err)
				}
			} else if err != nil || string(data) != atLimit {
				t.Fatalf("download returned %d bytes, %v; want exact-limit payload", len(data), err)
			}
		})
	}
}

func TestOpenSubtitlesDownloadAppliesOnlyQualifiedAccountDeadlines(t *testing.T) {
	const utc = `"reset_time_utc":"2026-11-23T06:00:00.000Z"`
	reset := time.Date(2026, 11, 23, 6, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, metadata string
		refused        bool
		expiredContent bool
		wantSkip       bool
	}{
		{name: "last allowance completes", metadata: `"remaining":0,` + utc, wantSkip: true},
		{name: "last allowance consumed even if content expired", metadata: `"remaining":0,` + utc, expiredContent: true, wantSkip: true},
		{name: "account quota refusal", metadata: utc, refused: true, wantSkip: true},
		{name: "missing reset on refusal", refused: true},
		{name: "allowance remains", metadata: `"remaining":1,` + utc},
		{name: "missing counter is not zero", metadata: utc},
		{name: "string counter is not zero", metadata: `"remaining":"0",` + utc},
		{name: "malformed reset does not invalidate content", metadata: `"remaining":0,"reset_time_utc":{}`},
		{name: "relative reset cannot set a deadline", metadata: `"remaining":0,"reset_time":"23 hours and 59 minutes"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, pool, _ := openStore(t)
			ctx := t.Context()
			var hops, fetches int
			client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
				hops++
				switch req.URL.String() {
				case openSubtitlesAPI + "login":
					return openSubtitlesResponse(req, 200, `{"token":"dummy-token","user":{"user_id":77}}`), nil
				case openSubtitlesAPI + "download":
					extra := ""
					if tc.metadata != "" {
						extra = "," + tc.metadata
					}
					if tc.refused {
						return openSubtitlesResponse(req, 406, `{"message":"`+openSubtitlesQuotaMessage+`"`+extra+`}`), nil
					}
					return openSubtitlesResponse(req, 200, `{"link":"`+openSubtitlesContent+`"`+extra+`}`), nil
				case openSubtitlesContent:
					fetches++
					if tc.expiredContent {
						return openSubtitlesResponse(req, 410, ""), nil
					}
					return openSubtitlesResponse(req, 200, validSRT), nil
				case openSubtitlesAPI + "subtitles?imdb_id=133093&languages=en":
					return openSubtitlesResponse(req, 200, `{"data":[]}`), nil
				default:
					t.Fatal("unexpected request target")
					return nil, nil
				}
			})}
			domain := New(store, []Driver{OpenSubtitlesDriver{}}, Clients{Direct: client})
			now := reset.Add(-time.Nanosecond)
			domain.now = func() time.Time { return now }
			account, err := domain.Create(ctx, OpenSubtitlesCom, Change{Name: new("Movies"), Priority: new(int32(1)), Enabled: new(true), Credentials: &Credentials{
				APIKey: "dummy-key", Username: "dummy-user", Password: "dummy-password",
			}})
			must(t, err)
			candidate := Candidate{ID: "42", Kind: account.Kind, ProviderID: account.ID}
			data, attempted, err := domain.Download(ctx, candidate)
			switch {
			case tc.refused:
				if failure := safeFailure(err); !attempted || failure == nil || failure.Failure != QuotaExceeded || fetches != 0 {
					t.Fatalf("refused allowance: attempted=%t, fetches=%d, error=%v", attempted, fetches, err)
				}
			case tc.expiredContent:
				if failure := safeFailure(err); !attempted || failure == nil || failure.Failure != Unreachable || fetches != 1 {
					t.Fatalf("expired link: attempted=%t, fetches=%d, error=%v", attempted, fetches, err)
				}
			default:
				if !attempted || err != nil || string(data) != validSRT || fetches != 1 {
					t.Fatalf("allowed download: attempted=%t, %d bytes, fetches=%d, error=%v", attempted, len(data), fetches, err)
				}
			}
			query := movieWant
			query.Interactive = true
			before := hops
			_, err = domain.Candidates(ctx, query)
			must(t, err)
			if !tc.wantSkip {
				if hops != before+1 {
					t.Fatal("unqualified reset suppressed a search")
				}
				return
			}
			if _, attempted, err := domain.Download(ctx, candidate); attempted || err != nil || hops != before {
				t.Fatalf("quota allowed a request before reset: attempted=%t, error=%v, new hops=%d", attempted, err, hops-before)
			}
			if got := callResults(t, pool, account.ID); len(got) != 2 {
				t.Fatalf("quota skips wrote rows: %v", got)
			}
			now = reset
			_, err = domain.Candidates(ctx, query)
			must(t, err)
			if hops != before+1 {
				t.Fatal("quota still suppressed a search at its exact reset time")
			}
		})
	}
}

const openSubtitlesQuotaMessage = "You have downloaded your allowed 20 subtitles for 24h."

func TestOpenSubtitlesDownloadRefusalNeedsQualifiedQuotaEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, credentials, body string
		status                  int
		failure                 Failure
		reset                   time.Time
		retry                   time.Duration
	}{
		{
			name: "published exhaustion shape", status: 406, failure: QuotaExceeded,
			body:  `{"message":"` + openSubtitlesQuotaMessage + `","reset_time_utc":"2026-11-23T06:00:00.000Z"}`,
			reset: time.Date(2026, 11, 23, 6, 0, 0, 0, time.UTC),
		},
		{
			name: "exhaustion with relative reset only", status: 406, failure: QuotaExceeded,
			body: `{"message":"You have downloaded your allowed 5 subtitles for 24h.","reset_time":"23 hours and 59 minutes"}`,
		},
		{
			name: "zone-less reset does not suppress attempts", status: 406, failure: QuotaExceeded,
			body: `{"message":"` + openSubtitlesQuotaMessage + `","reset_time_utc":"2026-11-23T06:00:00"}`,
		},
		{
			name: "wrong reset type does not hide exhaustion", status: 406, failure: QuotaExceeded,
			body: `{"message":"` + openSubtitlesQuotaMessage + `","reset_time_utc":1795413600}`,
		},
		{
			name: "invalid timezone does not set a deadline", status: 406, failure: QuotaExceeded,
			body: `{"message":"` + openSubtitlesQuotaMessage + `","reset_time_utc":"2026-11-23T06:00:00+00:60"}`,
		},
		{
			name: "invalid file ID with counters", status: 406, failure: InvalidResponse,
			body: `{"message":"Invalid file_id","remaining":0,"reset_time_utc":"2099-01-01T00:00:00Z"}`,
		},
		{
			name: "message merely quotes the quota signal", status: 406, failure: InvalidResponse,
			body: `{"message":"Invalid file_id. ` + openSubtitlesQuotaMessage + `"}`,
		},
		{name: "malformed response", status: 406, failure: InvalidResponse, body: `<html>dummy failure</html>`},
		{
			name: "quota text on a rate limit", status: 429, failure: RateLimited, retry: 2 * time.Minute,
			body: `{"message":"` + openSubtitlesQuotaMessage + `","reset_time_utc":"2099-01-01T00:00:00Z"}`,
		},
		{
			name: "anonymous quota is not account quota", credentials: openSubtitlesApp, status: 406, failure: InvalidResponse,
			body: `{"message":"` + openSubtitlesQuotaMessage + `","reset_time_utc":"2099-01-01T00:00:00Z"}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var posts int
			client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
				switch req.URL.String() {
				case openSubtitlesAPI + "login":
					return openSubtitlesResponse(req, 200, `{"token":"dummy-token","user":{"user_id":77}}`), nil
				case openSubtitlesAPI + "download":
					posts++
					res := openSubtitlesResponse(req, tc.status, tc.body)
					if tc.retry != 0 {
						res.Header.Set("Retry-After", "120")
					}
					return res, nil
				default:
					t.Fatal("download refusal led to another hop")
					return nil, nil
				}
			})}
			credentials := tc.credentials
			if credentials == "" {
				credentials = openSubtitlesAccount
			}
			session := openSubtitlesFixtureSession(t, `{}`, credentials, client)
			data, err := session.Download(t.Context(), Candidate{ID: "42"})
			failure := safeFailure(err)
			if failure == nil || failure.Failure != tc.failure || !failure.QuotaReset.Equal(tc.reset) || failure.RetryAfter != tc.retry ||
				len(data) != 0 || posts != 1 {
				t.Fatalf("download: %d bytes, error=%+v, %d POSTs; want category=%q, reset=%v, retry=%v", len(data), err, posts, tc.failure, tc.reset, tc.retry)
			}
			if err.Error() != string(tc.failure) || errors.Unwrap(err) != nil {
				t.Fatal("refusal exposed upstream diagnostics")
			}
		})
	}
}
