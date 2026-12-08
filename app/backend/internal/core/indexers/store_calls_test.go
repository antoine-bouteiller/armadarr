package indexers_test

import (
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
)

func TestStoreRecordsCallsAndAggregatesRecentStatistics(t *testing.T) {
	store, pool, _ := openIndexerStore(t)
	ctx := t.Context()
	id := storeBuiltin(t, store, indexers.Knaben).ID
	count := 3
	elapsed := func(ms time.Duration) *time.Duration {
		v := ms * time.Millisecond
		return &v
	}
	calls := []struct {
		kind    string
		query   string
		failure indexers.Failure
		elapsed *time.Duration
		count   *int
	}{
		{"automatic_search", "Some show", "", elapsed(100), &count},
		{"interactive_search", "Some show", indexers.Unreachable, elapsed(900), nil},
		{"rss", "", "", elapsed(200), &count},
		{"grab", "", "", nil, nil},
		{"grab", "", "", elapsed(100), nil},
		{"test", "", "", elapsed(201), nil},
	}
	for _, call := range calls {
		if err := store.Record(ctx, id, call.kind, call.query, call.failure, call.elapsed, call.count); err != nil {
			t.Fatalf("record %s: %v", call.kind, err)
		}
	}
	var magnetRows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM indexer_calls
		WHERE indexer_id = $1 AND kind = 'grab' AND elapsed_ms IS NULL AND failure IS NULL AND result_count IS NULL`, id).Scan(&magnetRows); err != nil || magnetRows != 1 {
		t.Fatalf("untimed successful magnet records: got %d, %v", magnetRows, err)
	}
	var query string
	var results int
	if err := pool.QueryRow(ctx, `SELECT query, result_count FROM indexer_calls
		WHERE indexer_id = $1 AND kind = 'automatic_search' AND failure IS NULL`, id).Scan(&query, &results); err != nil || query != "Some show" || results != 3 {
		t.Fatalf("successful search: query %q, results %d, %v", query, results, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO indexer_calls (indexer_id, occurred_at, kind, query, elapsed_ms) VALUES
		($1, now() - interval '10 days', 'grab', '', 300), ($1, now() - interval '91 days', 'automatic_search', 'old', 800)`, id); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, tc := range []struct {
		days int
		want indexers.Stats
	}{
		{7, indexers.Stats{IndexerID: id, Queries: 2, RSSQueries: 1, Grabs: 2, Failures: 1, MeanResponse: 150250 * time.Microsecond}},
		{30, indexers.Stats{IndexerID: id, Queries: 2, RSSQueries: 1, Grabs: 3, Failures: 1, MeanResponse: 180200 * time.Microsecond}},
		{120, indexers.Stats{IndexerID: id, Queries: 2, RSSQueries: 1, Grabs: 3, Failures: 1, MeanResponse: 180200 * time.Microsecond}},
	} {
		stats, err := store.Stats(ctx, now.AddDate(0, 0, -tc.days))
		if err != nil || len(stats) != 5 {
			t.Fatalf("%d-day stats: got %d rows, %v", tc.days, len(stats), err)
		}
		found := false
		for _, got := range stats {
			want := indexers.Stats{IndexerID: got.IndexerID}
			if got.IndexerID == id {
				found, want = true, tc.want
			}
			if got != want {
				t.Errorf("%d-day stats: got %+v, want %+v", tc.days, got, want)
			}
		}
		if !found {
			t.Errorf("%d-day stats omitted indexer %d", tc.days, id)
		}
	}
}

func TestStorePrunesOnlyExpiredCallsAndCascadesOnFeedDeletion(t *testing.T) {
	store, pool, _ := openIndexerStore(t)
	ctx := t.Context()
	name := "Disposable feed"
	feed, err := store.Create(ctx, indexers.Change{Name: &name, Settings: []byte(`{"url":"https://feed.example/api"}`)})
	if err != nil {
		t.Fatal(err)
	}
	builtin := storeBuiltin(t, store, indexers.Knaben).ID
	if _, err := pool.Exec(ctx, `INSERT INTO indexer_calls (indexer_id, occurred_at, kind, query, elapsed_ms) VALUES
		($1, now() - interval '1 day', 'rss', '', 100), ($2, now() - interval '10 days', 'test', '', 100),
		($2, now() - interval '91 days', 'test', '', 100)`, feed.ID, builtin); err != nil {
		t.Fatal(err)
	}
	if err := store.Prune(ctx); err != nil {
		t.Fatal(err)
	}
	checkRemaining := func(want int, who int32) {
		t.Helper()
		var remaining int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM indexer_calls WHERE indexer_id = $1`, who).Scan(&remaining); err != nil || remaining != want {
			t.Fatalf("remaining call rows for %d: got %d, %v, want %d", who, remaining, err, want)
		}
	}
	checkRemaining(1, feed.ID)
	checkRemaining(1, builtin)
	if err := store.Delete(ctx, feed.ID); err != nil {
		t.Fatal(err)
	}
	checkRemaining(0, feed.ID)
	checkRemaining(1, builtin)
}
