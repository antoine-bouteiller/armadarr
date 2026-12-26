package translate

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

const geminiHello = `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"[{\"index\":0,\"text\":\"Hello\"}]"}]}}]}`

type providerSuite struct {
	*Providers
	pool   *pgxpool.Pool
	clock  time.Time
	hosts  []string
	reply  func(*http.Request) *http.Response
	issued func() []tasks.StoredIssue
	calls  func() []string
}

// newProviders enables both providers and replies through suite.reply.
func newProviders(t *testing.T) *providerSuite {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cipher, err := secrets.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	suite := &providerSuite{pool: pool, clock: time.Now()}
	client := &http.Client{Transport: chainTransport(func(req *http.Request) (*http.Response, error) {
		suite.hosts = append(suite.hosts, req.URL.Host)
		return suite.reply(req), nil
	})}
	suite.Providers = NewProviders(pool, settings.NewTranslationStore(pool, cipher), client)
	suite.now = func() time.Time { return suite.clock }
	suite.issued = func() []tasks.StoredIssue {
		t.Helper()
		issues, err := tasks.NewStore(pool).ListIssues(t.Context(), true)
		if err != nil {
			t.Fatal(err)
		}
		return issues
	}
	suite.calls = func() []string {
		t.Helper()
		var calls []string
		if err := pool.QueryRow(t.Context(), `SELECT coalesce(array_agg(provider || ' ' || kind || ' ' || coalesce(failure::text, 'ok') ORDER BY id), '{}')
			FROM translation_provider_calls`).Scan(&calls); err != nil {
			t.Fatal(err)
		}
		return calls
	}
	suite.change(t, Gemini, Change{Enabled: new(true), Model: new("test-model"), APIKey: new("test-key")})
	suite.change(t, GoogleTranslate, Change{Enabled: new(true)})
	return suite
}

func (suite *providerSuite) change(t *testing.T, kind Kind, change Change) Provider {
	t.Helper()
	provider, err := suite.Update(t.Context(), kind, change)
	if err != nil {
		t.Fatal(err)
	}
	return provider
}

// translate runs one translation in a new run and returns the hosts it contacted.
func (suite *providerSuite) translate(t *testing.T) ([]string, error) {
	t.Helper()
	chain, err := suite.Chain(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	suite.hosts = nil
	_, err = chain.Translate(t.Context(), "fr", "en", []string{"Bonjour"})
	return suite.hosts, err
}

func TestRepeatedFailuresBackOffOneProviderAndOpenItsIssue(t *testing.T) {
	suite := newProviders(t)
	geminiReply := func(status int, body string) {
		suite.reply = func(req *http.Request) *http.Response {
			if req.URL.Host == geminiHost {
				return chainResponse(status, body)
			}
			return chainResponse(http.StatusOK, `<div class="t0">Hello</div>`)
		}
	}
	expect := func(want ...string) {
		t.Helper()
		if hosts, err := suite.translate(t); err != nil || !slices.Equal(hosts, want) {
			t.Fatalf("contacted %v, %v; want %v", hosts, err, want)
		}
	}

	geminiReply(http.StatusTooManyRequests, "")
	expect(geminiHost, googleHost)
	if issues := suite.issued(); len(issues) != 0 {
		t.Fatalf("one failure opened %+v", issues)
	}
	expect(googleHost) // The next run skips the provider in backoff.
	listed, err := suite.List(t.Context())
	if err != nil || len(listed) != 2 || listed[0].Kind != Gemini || !listed[0].BackoffUntil.Equal(suite.clock.Add(5*time.Minute)) || !listed[1].BackoffUntil.IsZero() {
		t.Fatalf("List = %+v, %v; want Gemini first, in backoff for 5 minutes", listed, err)
	}

	suite.clock = suite.clock.Add(5 * time.Minute)
	expect(geminiHost, googleHost)
	issues := suite.issued()
	if len(issues) != 1 || issues[0].Source != "subtitles.translation" || issues[0].Scope != "provider/gemini" ||
		issues[0].Reason != "subtitle_provider_failing" || issues[0].Params["name"] != "Gemini" || issues[0].Params["failure"] != "rate_limited" {
		t.Fatalf("second consecutive failure: %+v", issues)
	}

	suite.clock = suite.clock.Add(10 * time.Minute)
	geminiReply(http.StatusOK, geminiHello)
	expect(geminiHost)
	if issues := suite.issued(); len(issues) != 0 {
		t.Fatalf("a success kept %+v", issues)
	}
	want := []string{
		"gemini translation rate_limited", "google_translate translation ok", "google_translate translation ok",
		"gemini translation rate_limited", "google_translate translation ok", "gemini translation ok",
	}
	if calls := suite.calls(); !slices.Equal(calls, want) {
		t.Fatalf("recorded calls = %q; want %q", calls, want)
	}
}

func TestUnusableTextIsRecordedWithoutBackoff(t *testing.T) {
	suite := newProviders(t)
	suite.reply = func(*http.Request) *http.Response {
		return chainResponse(http.StatusOK, `{"candidates":[{"finishReason":"SAFETY"}]}`)
	}
	for range 2 {
		if hosts, err := suite.translate(t); err == nil || errors.Is(err, ErrLimit) || !strings.Contains(err.Error(), "SAFETY") || !slices.Equal(hosts, []string{geminiHost}) {
			t.Fatalf("contacted %v, %v; want the Gemini finish reason without failover", hosts, err)
		}
	}
	if issues := suite.issued(); len(issues) != 0 {
		t.Fatalf("unusable text opened %+v", issues)
	}
	if want := slices.Repeat([]string{"gemini translation invalid_response"}, 2); !slices.Equal(suite.calls(), want) {
		t.Fatalf("recorded calls = %q; want %q", suite.calls(), want)
	}
}

func TestDisablingAProviderClearsItsHealthEvenDuringACall(t *testing.T) {
	suite := newProviders(t)
	suite.change(t, GoogleTranslate, Change{Enabled: new(false)})
	suite.reply = func(*http.Request) *http.Response { return chainResponse(http.StatusForbidden, "") }
	for range 2 {
		if _, err := suite.translate(t); err == nil {
			t.Fatal("want an upstream failure")
		}
		suite.clock = suite.clock.Add(time.Hour)
	}
	if issues := suite.issued(); len(issues) != 1 {
		t.Fatalf("two failures: %+v", issues)
	}
	suite.reply = func(*http.Request) *http.Response {
		suite.change(t, Gemini, Change{Enabled: new(false)})
		return chainResponse(http.StatusForbidden, "")
	}
	if _, err := suite.translate(t); err == nil {
		t.Fatal("want an upstream failure")
	}
	if issues := suite.issued(); len(issues) != 0 {
		t.Fatalf("a disabled provider kept %+v", issues)
	}
	if _, err := suite.Chain(t.Context()); !errors.Is(err, ErrNoEngines) {
		t.Fatalf("Chain = %v; want no enabled provider", err)
	}
	if provider := suite.change(t, Gemini, Change{Enabled: new(true)}); !provider.BackoffUntil.IsZero() {
		t.Fatalf("enabled again with a stale backoff: %+v", provider)
	}
}

func TestProviderTestUsesSavedSettingsWithoutAffectingADisabledProvider(t *testing.T) {
	suite := newProviders(t)
	suite.change(t, Gemini, Change{Enabled: new(false)})
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   Failure
	}{
		{"success", http.StatusOK, geminiHello, ""},
		// Recorded from the live API with an unknown key.
		{"unknown key", http.StatusBadRequest, `{"error":{"code":400,"status":"INVALID_ARGUMENT","details":[{"reason":"API_KEY_INVALID"}]}}`, Unauthorized},
		{"other bad request", http.StatusBadRequest, `{"error":{"code":400,"status":"INVALID_ARGUMENT"}}`, InvalidResponse},
		{"forbidden", http.StatusForbidden, "", Unauthorized},
		{"limited", http.StatusTooManyRequests, "", RateLimited},
		{"no reply", 0, "", Unreachable},
	} {
		suite.reply = func(req *http.Request) *http.Response {
			var body json.RawMessage
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil || req.Header.Get("x-goog-api-key") != "test-key" {
				t.Fatalf("%s: test did not use the saved key: %v", tc.name, err)
			}
			if tc.status == 0 {
				return nil
			}
			return chainResponse(tc.status, tc.body)
		}
		if outcome, err := suite.Test(t.Context(), Gemini); err != nil || outcome.Failure != tc.want {
			t.Fatalf("%s: Test = %+v, %v; want failure %q", tc.name, outcome, err, tc.want)
		}
	}
	if issues := suite.issued(); len(issues) != 0 || len(suite.calls()) != 6 {
		t.Fatalf("tests of a disabled provider: issues %+v, calls %q", issues, suite.calls())
	}
	suite.reply = func(*http.Request) *http.Response {
		response := chainResponse(http.StatusOK, `<form id="captcha-form"></form>`)
		response.Header.Set("Retry-After", "3600")
		return response
	}
	if outcome, err := suite.Test(t.Context(), GoogleTranslate); err != nil || outcome.Failure != Blocked {
		t.Fatalf("challenged Test = %+v, %v; want blocked", outcome, err)
	}

	suite.change(t, Gemini, Change{ClearAPIKey: true})
	suite.hosts = nil
	if _, err := suite.Test(t.Context(), Gemini); !errors.Is(err, ErrPrecondition) || len(suite.hosts) != 0 {
		t.Fatalf("Test without a key = %v after %v; want no request", err, suite.hosts)
	}
	ctx, cancel := context.WithCancel(t.Context())
	recorded := len(suite.calls())
	suite.reply = func(*http.Request) *http.Response {
		cancel()
		return chainResponse(http.StatusServiceUnavailable, "")
	}
	if _, err := suite.Test(ctx, GoogleTranslate); !errors.Is(err, context.Canceled) || len(suite.calls()) != recorded {
		t.Fatalf("canceled Test = %v with calls %q; want no record", err, suite.calls())
	}
}

func TestStatsCountTranslationsAndPruneKeepsNinetyDays(t *testing.T) {
	suite := newProviders(t)
	ctx := t.Context()
	seed := func(age time.Duration, kind, failure string, elapsed int) {
		t.Helper()
		if _, err := suite.pool.Exec(ctx, `INSERT INTO translation_provider_calls (provider, occurred_at, kind, failure, elapsed_ms)
			VALUES ('gemini', $1, $2::text::translation_provider_call_kind, NULLIF($3, '')::subtitle_provider_call_failure, $4)`,
			suite.clock.Add(-age), kind, failure, elapsed); err != nil {
			t.Fatal(err)
		}
	}
	const day = 24 * time.Hour
	seed(time.Hour, "translation", "", 100)
	seed(2*day, "translation", "", 300)
	seed(2*day, "test", "unauthorized", 9000)
	seed(89*day, "translation", "unreachable", 9000)
	seed(91*day, "translation", "", 9000)
	stats := func(days int) Stats {
		t.Helper()
		rows, err := suite.Stats(ctx, suite.clock.Add(-time.Duration(days)*day))
		if err != nil || len(rows) != 2 || rows[1] != (Stats{Kind: GoogleTranslate}) {
			t.Fatalf("Stats = %+v, %v; want an empty Google Translate row", rows, err)
		}
		return rows[0]
	}
	for days, want := range map[int]Stats{
		1:  {Kind: Gemini, Translations: 1, MeanResponse: 100 * time.Millisecond},
		7:  {Kind: Gemini, Translations: 2, Failures: 1, MeanResponse: 200 * time.Millisecond},
		90: {Kind: Gemini, Translations: 3, Failures: 2, MeanResponse: 200 * time.Millisecond},
	} {
		if got := stats(days); got != want {
			t.Errorf("%d days = %+v; want %+v", days, got, want)
		}
	}
	if err := suite.Prune(ctx); err != nil {
		t.Fatal(err)
	}
	if calls := suite.calls(); len(calls) != 4 {
		t.Fatalf("calls after prune = %q; want the 4 within 90 days", calls)
	}
}

func TestRunDropsAProviderOnlyAfterTwoConsecutiveOutages(t *testing.T) {
	suite := newProviders(t)
	suite.change(t, Gemini, Change{Enabled: new(false)})
	// A nil response is a transport failure.
	outage := func(*http.Request) *http.Response { return nil }
	hello := func(*http.Request) *http.Response {
		return chainResponse(http.StatusOK, `<div class="t0">Hello</div>`)
	}
	rejected := func(*http.Request) *http.Response { return chainResponse(http.StatusForbidden, "") }
	type step struct {
		reply     func(*http.Request) *http.Response
		requested bool
	}
	for _, tc := range []struct {
		name  string
		steps []step
	}{
		{"outages", []step{{outage, true}, {hello, true}, {outage, true}, {outage, true}, {hello, false}}},
		{"rejected credentials", []step{{rejected, true}, {hello, false}}},
	} {
		// Leave the backoff of the previous run.
		suite.clock = suite.clock.Add(24 * time.Hour)
		chain, err := suite.Chain(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for i, step := range tc.steps {
			suite.hosts, suite.reply = nil, step.reply
			_, err := chain.Translate(t.Context(), "fr", "en", []string{"Bonjour"})
			if requested := len(suite.hosts) == 1; requested != step.requested || errors.Is(err, ErrLimit) == step.requested {
				t.Fatalf("%s: want %d sent %v, %v; want a request: %v", tc.name, i+1, suite.hosts, err, step.requested)
			}
		}
	}
	chain, err := suite.Chain(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	suite.hosts = nil
	if _, err := chain.Translate(t.Context(), "fr", "en", []string{"Bonjour"}); !errors.Is(err, ErrLimit) || len(suite.hosts) != 0 {
		t.Fatalf("a new run during backoff sent %v, %v", suite.hosts, err)
	}
}
