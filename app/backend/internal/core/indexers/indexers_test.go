package indexers_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

type indexersFixture struct {
	pool       *pgxpool.Pool
	store      *indexers.Store
	issueStore *tasks.Store
	manager    *tasks.Manager
	client     *http.Client
	solving    *http.Client
	cipher     *secrets.Cipher
}

func newIndexersFixture(t *testing.T) indexersFixture {
	t.Helper()
	store, pool, cipher := openIndexerStore(t)
	issueStore := tasks.NewStore(pool)
	return indexersFixture{pool, store, issueStore, tasks.NewManager(issueStore), &http.Client{}, &http.Client{}, cipher}
}

func (fixture indexersFixture) new(drivers ...indexers.Driver) *indexers.Indexers {
	return indexers.New(fixture.store, drivers, indexers.Clients{Direct: fixture.client, Solving: fixture.solving}, fixture.issueStore.Reporter("indexers.calls"), fixture.manager)
}

func (fixture indexersFixture) builtIn(t *testing.T, kind indexers.Kind) indexers.Config {
	t.Helper()
	rows, err := fixture.store.List(t.Context())
	must(t, err)
	for _, row := range rows {
		if row.Kind == kind {
			return row
		}
	}
	t.Fatalf("no indexer of kind %q", kind)
	return indexers.Config{}
}

func (fixture indexersFixture) enabled(t *testing.T, kind indexers.Kind) indexers.Config {
	t.Helper()
	row := fixture.builtIn(t, kind)
	// This is fixture data; the configuration wrapper is exercised independently.
	if kind == indexers.YggReborn {
		sealed := fixture.cipher.Seal([]byte(`{"passkey":"configured"}`), "indexers.secrets:"+strconv.Itoa(int(row.ID)))
		_, err := fixture.pool.Exec(t.Context(), `UPDATE indexers SET secrets = $2 WHERE id = $1`, row.ID, sealed)
		must(t, err)
	}
	_, err := fixture.pool.Exec(t.Context(), `UPDATE indexers SET enabled = true WHERE id = $1`, row.ID)
	must(t, err)
	row, err = fixture.store.Get(t.Context(), row.ID)
	must(t, err)
	return row
}

func (fixture indexersFixture) callCount(t *testing.T) int {
	t.Helper()
	var count int
	must(t, fixture.pool.QueryRow(t.Context(), `SELECT count(*) FROM indexer_calls`).Scan(&count))
	return count
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (fixture indexersFixture) config(t *testing.T, domain *indexers.Indexers, id int32) indexers.Config {
	t.Helper()
	rows, err := domain.List(t.Context())
	must(t, err)
	for _, row := range rows {
		if row.ID == id {
			return row
		}
	}
	t.Fatalf("no indexer %d", id)
	return indexers.Config{}
}

func (fixture indexersFixture) warmPool(t *testing.T, count int) {
	t.Helper()
	// pgx must not create new pool connections inside and outside a synctest bubble.
	// MaxConns defaults to max(4, NumCPU), so a larger count would block forever on small runners.
	for range min(count, int(fixture.pool.Config().MaxConns)) {
		conn, err := fixture.pool.Acquire(t.Context())
		must(t, err)
		defer conn.Release()
	}
}

func TestDisabledTestWritesARecordWithoutOpeningHealthIssue(t *testing.T) {
	fixture := newIndexersFixture(t)
	row := fixture.builtIn(t, indexers.Knaben)
	domain := fixture.new(driverWithSession(indexers.Knaben, stubSession{recent: func(context.Context) ([]indexers.Release, error) {
		return nil, &indexers.Error{Failure: indexers.Blocked}
	}}))
	enabled := true
	updated, err := domain.Update(t.Context(), row.ID, indexers.Change{Enabled: &enabled})
	must(t, err)
	if !updated.Enabled || updated.ID != row.ID {
		t.Fatalf("enable returned %+v; want the same ID enabled", updated)
	}
	enabled = false
	_, err = domain.Update(t.Context(), row.ID, indexers.Change{Enabled: &enabled})
	must(t, err)
	for i := range 2 {
		outcome, err := domain.Test(t.Context(), row.ID)
		must(t, err)
		if outcome.IndexerID != row.ID || outcome.Failure != indexers.Blocked || outcome.Skipped {
			t.Fatalf("test %d outcome = %+v", i, outcome)
		}
	}
	fixture.expectIssue(t, row.ID, "", "")
	if cfg := fixture.config(t, domain, row.ID); cfg.Enabled || !cfg.BackoffUntil.IsZero() {
		t.Errorf("disabled indexer exposes active health state: %+v", cfg)
	}
	var testRows int
	must(t, fixture.pool.QueryRow(t.Context(), `SELECT count(*) FROM indexer_calls WHERE indexer_id = $1 AND kind = 'test' AND failure = 'blocked' AND query = ''`, row.ID).Scan(&testRows))
	if testRows != 2 || fixture.callCount(t) != 2 {
		t.Errorf("got %d matching test rows (%d total); want 2 of 2", testRows, fixture.callCount(t))
	}
}

func TestSessionIsReusedUntilSettingsOrCredentialsChange(t *testing.T) {
	fixture := newIndexersFixture(t)
	var opens []string
	domain := fixture.new(stubDriver{kind: indexers.Torznab, open: func(settings, key json.RawMessage, client *http.Client) (indexers.Session, error) {
		if client != fixture.client {
			t.Error("driver did not receive the supplied HTTP client")
		}
		var feed struct {
			URL string `json:"url"`
		}
		var secrets struct {
			APIKey string `json:"api_key"`
		}
		must(t, json.Unmarshal(settings, &feed))
		if key != nil {
			must(t, json.Unmarshal(key, &secrets))
		}
		opens = append(opens, feed.URL+"/"+secrets.APIKey)
		return stubSession{recent: func(context.Context) ([]indexers.Release, error) { return nil, nil }}, nil
	}})
	name, key := "My stub feed", "old"
	row, err := domain.Create(t.Context(), indexers.Change{Name: &name, Settings: json.RawMessage(`{"url":"https://old.example.test"}`), APIKey: &key})
	must(t, err)
	enabled := true
	_, err = domain.Update(t.Context(), row.ID, indexers.Change{Enabled: &enabled})
	must(t, err)
	call := func() {
		t.Helper()
		outcome, err := domain.Test(t.Context(), row.ID)
		must(t, err)
		if outcome.Failure != "" {
			t.Fatalf("test failed: %+v", outcome)
		}
	}
	call()
	call()
	_, err = domain.Update(t.Context(), row.ID, indexers.Change{Settings: json.RawMessage(`{"url":"https://new.example.test"}`)})
	must(t, err)
	call()
	key = "new"
	_, err = domain.Update(t.Context(), row.ID, indexers.Change{APIKey: &key})
	must(t, err)
	call()
	call()
	want := []string{"https://old.example.test/old", "https://new.example.test/", "https://new.example.test/new"}
	if !slices.Equal(opens, want) {
		t.Errorf("opened settings and credentials = %v; want %v", opens, want)
	}
}

func TestYggRebornPasskeyIsRequiredAndDoesNotReachStoredCall(t *testing.T) {
	fixture := newIndexersFixture(t)
	row := fixture.builtIn(t, indexers.YggReborn)
	const secret = "k-secret"
	const target = "https://example.test/file?passkey=" + secret
	domain := fixture.new(driverWithSession(indexers.YggReborn, stubSession{search: func(context.Context, indexers.Query) ([]indexers.Release, error) {
		return []indexers.Release{{
			Title: "Example " + secret, TorrentURL: target,
			DetailsURL: "https://example.test/show/" + secret,
			Magnet:     "magnet:?tr=https%3A%2F%2Fexample.test%2F%6B-secret",
		}}, nil
	}}))
	enabled := true
	if _, err := domain.Update(t.Context(), row.ID, indexers.Change{Enabled: &enabled}); !errors.Is(err, indexers.ErrPrecondition) {
		t.Fatalf("enable without passkey = %v; want precondition failure", err)
	}
	if _, err := domain.Test(t.Context(), row.ID); !errors.Is(err, indexers.ErrPrecondition) || fixture.callCount(t) != 0 {
		t.Fatalf("test without passkey = %v with %d call rows; want precondition failure and no record", err, fixture.callCount(t))
	}
	key := secret
	updated, err := domain.Update(t.Context(), row.ID, indexers.Change{Passkey: &key})
	must(t, err)
	if !updated.HasPasskey || updated.Enabled || strings.Contains(fmt.Sprintf("%+v", updated), key) {
		t.Fatal("saving a passkey enabled the source or exposed the passkey")
	}
	_, err = domain.Update(t.Context(), row.ID, indexers.Change{Enabled: &enabled})
	must(t, err)
	result, err := domain.Search(t.Context(), indexers.Automatic, indexers.LastResort, indexers.Query{MediaKind: indexers.Movie, Titles: []string{"A movie"}}, nil)
	must(t, err)
	if len(result.Releases) != 1 || result.Releases[0].TorrentURL != target {
		t.Fatal("the server-side release lost its torrent URL")
	}
	public := result.Releases[0]
	if strings.Contains(public.Title, secret) || public.DetailsURL != "" || public.Magnet != "" {
		t.Fatal("a release exposed a plaintext or URL-escaped credential outside its torrent URL")
	}
	var leaks bool
	must(t, fixture.pool.QueryRow(t.Context(), `SELECT (SELECT settings LIKE '%' || $2 || '%' OR secrets LIKE '%' || $2 || '%' FROM indexers WHERE id = $1) OR EXISTS (SELECT FROM indexer_calls WHERE query LIKE '%' || $2 || '%')`, row.ID, key).Scan(&leaks))
	if leaks {
		t.Fatal("plaintext passkey found in configuration or call records")
	}
	updated, err = domain.Update(t.Context(), row.ID, indexers.Change{ClearPasskey: true})
	must(t, err)
	if updated.HasPasskey || updated.Enabled || updated.ID != row.ID || fixture.callCount(t) != 1 {
		t.Fatalf("clearing passkey changed identity, kept source enabled, or discarded history: %+v", updated)
	}
}

func TestTierChangesDoNotResumeRSSImplicitly(t *testing.T) {
	fixture := newIndexersFixture(t)
	row := fixture.enabled(t, indexers.Knaben)
	domain := fixture.new(driverWithSession(indexers.Knaben, stubSession{search: func(context.Context, indexers.Query) ([]indexers.Release, error) { return nil, nil }}))
	last, rss := true, true
	if _, err := domain.Update(t.Context(), row.ID, indexers.Change{LastResort: &last, RSS: &rss}); !errors.Is(err, indexers.ErrInvalid) {
		t.Fatalf("enable last resort and RSS together = %v; want invalid config", err)
	}
	updated, err := domain.Update(t.Context(), row.ID, indexers.Change{LastResort: &last})
	must(t, err)
	if !updated.LastResort || updated.RSS {
		t.Fatalf("last-resort update = %+v; want RSS cleared", updated)
	}
	sources, err := domain.RSSSources(t.Context())
	must(t, err)
	if len(sources) != 0 {
		t.Errorf("last-resort source in RSS list: %+v", sources)
	}
	if _, err := domain.Recent(t.Context(), row.ID); err == nil || fixture.callCount(t) != 0 {
		t.Errorf("last-resort RSS call produced err = %v and %d records; want no call", err, fixture.callCount(t))
	}
	q := indexers.Query{MediaKind: indexers.Movie}
	if _, err := domain.Search(t.Context(), indexers.Automatic, indexers.Regular, q, nil); err == nil {
		t.Error("regular search without eligible sources did not return an error")
	}
	result, err := domain.Search(t.Context(), indexers.Automatic, indexers.LastResort, q, nil)
	must(t, err)
	if len(result.Outcomes) != 1 || result.Outcomes[0].IndexerID != row.ID {
		t.Errorf("last-resort search outcomes = %+v; want Knaben", result.Outcomes)
	}
	last = false
	updated, err = domain.Update(t.Context(), row.ID, indexers.Change{LastResort: &last})
	must(t, err)
	if updated.LastResort || updated.RSS {
		t.Errorf("regular update reenabled RSS: %+v", updated)
	}
	_, err = domain.Update(t.Context(), row.ID, indexers.Change{RSS: &rss})
	must(t, err)
	sources, err = domain.RSSSources(t.Context())
	must(t, err)
	if len(sources) != 1 || sources[0].ID != row.ID {
		t.Errorf("explicitly enabled RSS sources = %+v; want Knaben", sources)
	}
}

func TestStatsAndScheduledPruningRetainTheMostRecentNinetyDays(t *testing.T) {
	fixture := newIndexersFixture(t)
	row := fixture.builtIn(t, indexers.Knaben)
	_, err := fixture.pool.Exec(t.Context(), `INSERT INTO indexer_calls (indexer_id, occurred_at, kind, query, failure, elapsed_ms) VALUES
		($1, now() - interval '1 day', 'automatic_search', 'recent', NULL, 100),
		($1, now() - interval '10 days', 'interactive_search', 'failed', 'blocked', 500),
		($1, now() - interval '10 days', 'grab', '', NULL, 300),
		($1, now() - interval '91 days', 'automatic_search', 'expired', NULL, 900)`, row.ID)
	must(t, err)
	domain := fixture.new()
	check := func(days int, want indexers.Stats) {
		t.Helper()
		stats, err := domain.Stats(t.Context(), time.Now().AddDate(0, 0, -days))
		must(t, err)
		for _, got := range stats {
			if got.IndexerID == row.ID {
				if got != want {
					t.Errorf("%d-day statistics = %+v; want %+v", days, got, want)
				}
				return
			}
		}
		t.Errorf("%d-day statistics missing indexer %d", days, row.ID)
	}
	check(7, indexers.Stats{IndexerID: row.ID, Queries: 1, MeanResponse: 100 * time.Millisecond})
	long := indexers.Stats{IndexerID: row.ID, Queries: 2, Grabs: 1, Failures: 1, MeanResponse: 200 * time.Millisecond}
	check(30, long)
	check(180, long)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	done := make(chan error, 1)
	go func() { done <- fixture.manager.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		must(t, <-done)
	})
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		statuses, err := fixture.manager.List(ctx)
		must(t, err)
		if len(statuses) != 1 || statuses[0].Name != "indexers.prune" {
			t.Fatalf("scheduled tasks = %+v; want indexers.prune", statuses)
		}
		if !statuses[0].FinishedAt.IsZero() {
			if statuses[0].Failure != nil || fixture.callCount(t) != 3 {
				t.Errorf("prune status = %+v and %d rows; want success and only the expired row deleted", statuses[0], fixture.callCount(t))
			}
			break
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("scheduled prune never finished")
		}
	}
	check(30, long)
}
