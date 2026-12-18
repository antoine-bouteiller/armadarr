package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

const validSRT = "1\n00:00:01,000 --> 00:00:02,000\nHello.\n\n"

var movieWant = Query{MediaKind: Movie, Title: "The Matrix", IMDbID: "tt0133093", Language: "en"}

type fixtureDriver struct {
	kind     Kind
	interval time.Duration
	open     func(json.RawMessage, json.RawMessage, *http.Client) (Session, error)
}

func (d fixtureDriver) Kind() Kind                 { return d.kind }
func (d fixtureDriver) MinInterval() time.Duration { return d.interval }
func (d fixtureDriver) MediaKinds() []MediaKind {
	if d.kind == Gestdown {
		return []MediaKind{Episode}
	}
	return []MediaKind{Movie, Episode}
}

func (d fixtureDriver) Open(settings, credentials json.RawMessage, client *http.Client) (Session, error) {
	return d.open(settings, credentials, client)
}

type fixtureSession struct {
	search   func(context.Context, Query) ([]Candidate, error)
	download func(context.Context, Candidate) ([]byte, error)
	test     func(context.Context) error
}

func (s fixtureSession) Search(ctx context.Context, query Query) ([]Candidate, error) {
	return s.search(ctx, query)
}

func (s fixtureSession) Download(ctx context.Context, candidate Candidate) ([]byte, error) {
	return s.download(ctx, candidate)
}

func (s fixtureSession) Test(ctx context.Context) error { return s.test(ctx) }

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func response(req *http.Request) *http.Response {
	return &http.Response{Request: req, StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(""))}
}

func request(ctx context.Context, client *http.Client, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://fixture.invalid/"+path, http.NoBody)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	return res.Body.Close()
}

func enableAccount(t *testing.T, domain *Providers, kind Kind, hash bool) Config {
	t.Helper()
	change := Change{Enabled: new(true)}
	if kind == OpenSubtitlesCom {
		change.Settings = &Settings{UseHash: hash}
		change.Credentials = &Credentials{APIKey: "fixture-key", Username: "fixture-user", Password: "fixture-password"}
	}
	return updateAccount(t, domain, kind, change)
}

func issueList(t *testing.T, pool *pgxpool.Pool) []tasks.StoredIssue {
	t.Helper()
	list, err := tasks.NewStore(pool).ListIssues(t.Context(), true)
	must(t, err)
	return list
}

func callResults(t *testing.T, pool *pgxpool.Pool, id int32) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT kind::text || ':' || coalesce(failure::text, '')
		FROM subtitle_provider_calls WHERE subtitle_provider_id = $1 ORDER BY id`, id)
	must(t, err)
	defer rows.Close()
	var results []string
	for rows.Next() {
		var result string
		must(t, rows.Scan(&result))
		results = append(results, result)
	}
	must(t, rows.Err())
	return results
}

func TestPayloadFailuresPreserveHealthAndInteractiveSearchBypassesBackoff(t *testing.T) {
	store, pool, _ := openStore(t)
	ctx := t.Context()
	var requests []string
	client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		requests = append(requests, req.URL.Path)
		return response(req), nil
	})}
	var searchErr error
	driver := fixtureDriver{kind: OpenSubtitlesCom, open: func(_, _ json.RawMessage, client *http.Client) (Session, error) {
		return fixtureSession{
			search: func(ctx context.Context, _ Query) ([]Candidate, error) {
				if err := request(ctx, client, "search"); err != nil {
					return nil, err
				}
				return []Candidate{{ID: "file", Language: "en"}}, searchErr
			},
			download: func(ctx context.Context, _ Candidate) ([]byte, error) {
				return []byte(validSRT + "2\nbroken cue\n"), request(ctx, client, "content")
			},
			test: func(ctx context.Context) error {
				if err := request(ctx, client, "test"); err != nil {
					return err
				}
				return &Error{Failure: Unauthorized, Err: fmt.Errorf("opaque credential-bearing response")}
			},
		}, nil
	}}
	domain := New(store, []Driver{driver}, Clients{Direct: client})
	now := time.Now()
	domain.now = func() time.Time { return now }
	account := enableAccount(t, domain, OpenSubtitlesCom, false)
	candidates, err := domain.Candidates(ctx, movieWant)
	must(t, err)
	if len(candidates) != 1 {
		t.Fatalf("got %d candidates", len(candidates))
	}
	searchErr = &Error{Failure: Unreachable}
	if found, err := domain.Candidates(ctx, movieWant); err != nil || len(found) != 0 {
		t.Fatalf("provider failure should neither abort nor keep partial results: %v, %v", found, err)
	}
	if len(issueList(t, pool)) != 0 {
		t.Fatal("first failure opened an issue")
	}
	_, attempted, err := domain.Download(ctx, candidates[0])
	if !attempted || err == nil || err.Error() != "invalid_response" || len(issueList(t, pool)) != 0 {
		t.Fatalf("malformed payload: attempted=%t error=%v", attempted, err)
	}
	var blocked int
	must(t, pool.QueryRow(ctx, `SELECT count(*) FROM subtitle_blocklist`).Scan(&blocked))
	if blocked != 0 {
		t.Fatal("payload failure entered the blocklist")
	}
	interactive := movieWant
	interactive.Interactive = true
	searchErr = &Error{Failure: RateLimited, RetryAfter: time.Hour}
	_, err = domain.Candidates(ctx, interactive)
	must(t, err)
	issues := issueList(t, pool)
	if subject := fmt.Sprint(account.ID); len(issues) != 1 || issues[0].Reason != "subtitle_provider_failing" ||
		issues[0].Source != "subtitles.providers" || issues[0].Scope != "provider/"+subject || issues[0].Subject != subject ||
		issues[0].Params["name"] != "OpenSubtitles.com" || issues[0].Params["failure"] != "rate_limited" {
		t.Fatalf("second failure issue = %+v", issues)
	}
	listed, err := domain.List(ctx)
	must(t, err)
	if !listed[0].BackoffUntil.Equal(now.Add(time.Hour)) {
		t.Fatalf("listed backoff = %v, want Retry-After deadline", listed[0].BackoffUntil)
	}
	now = now.Add(time.Hour - time.Second)
	searchErr = nil
	_, err = domain.Candidates(ctx, movieWant)
	must(t, err)
	if len(requests) != 4 {
		t.Fatalf("automatic search ignored Retry-After: %v", requests)
	}
	now = now.Add(time.Second)
	_, err = domain.Candidates(ctx, movieWant)
	must(t, err)
	if len(issueList(t, pool)) != 0 {
		t.Fatal("success did not clear issue")
	}
	searchErr = &Error{Failure: Unauthorized}
	for range 2 {
		_, err := domain.Candidates(ctx, interactive)
		must(t, err)
	}
	if len(issueList(t, pool)) != 1 {
		t.Fatal("interactive failures did not reopen the issue")
	}
	_, err = domain.Update(ctx, account.ID, Change{Enabled: new(false)})
	must(t, err)
	if len(issueList(t, pool)) != 0 {
		t.Fatal("disable did not clear issue")
	}
	_, attempted, err = domain.Download(ctx, candidates[0])
	if attempted || err != nil {
		t.Fatalf("disabled download: attempted=%t error=%v", attempted, err)
	}
	outcome, err := domain.Test(ctx, account.ID)
	must(t, err)
	if !outcome.Attempted || outcome.Failure != Unauthorized || len(issueList(t, pool)) != 0 {
		t.Fatalf("disabled test: %+v", outcome)
	}
	want := []string{
		"automatic_search:", "automatic_search:unreachable", "download:invalid_response", "interactive_search:rate_limited",
		"automatic_search:", "interactive_search:unauthorized", "interactive_search:unauthorized", "test:unauthorized",
	}
	if got := callResults(t, pool, account.ID); !slices.Equal(got, want) {
		t.Fatalf("recorded calls = %v, want %v", got, want)
	}
}
