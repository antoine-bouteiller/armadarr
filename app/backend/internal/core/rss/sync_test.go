package rss

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	// Open both connections before entering synctest. pgx's pool cannot create
	// connections from both inside and outside a synctest bubble.
	first, err := pool.Acquire(t.Context())
	must(t, err)
	defer first.Release()
	second, err := pool.Acquire(t.Context())
	must(t, err)
	second.Release()
	return pool
}

func TestSyncRetriesFailedHandoffsOnTaskSchedule(t *testing.T) {
	pool := newPool(t)
	id := configureIndexer(t, pool, indexers.Knaben, true, true)
	release := indexers.Release{
		Title: "New release", InfoHash: strings.Repeat("a", 40),
		TorrentURL: "https://tracker.invalid/download?passkey=credential",
	}
	revised := release
	revised.Seeders = 3
	polls := 0
	driver := recentDriver{indexers.Knaben, func(context.Context) ([]indexers.Release, error) {
		polls++
		if polls == 1 {
			return []indexers.Release{release}, nil
		}
		return []indexers.Release{revised}, nil
	}}
	synctest.Test(t, func(t *testing.T) {
		domain, manager := newIndexers(t, pool, driver)
		var handoffs atomic.Int32
		var batches [][]indexers.Release
		New(domain, evaluateFunc(func(_ context.Context, batch []indexers.Release) error {
			batches = append(batches, batch)
			if handoffs.Add(1) <= 6 {
				return errors.New(release.TorrentURL)
			}
			return nil
		}), manager)
		defer startTasks(t, manager)()
		synctest.Wait()

		for i, minutes := range []time.Duration{5, 10, 20, 40, 60, 60} {
			status := syncStatus(t, manager)
			if status.Failures != i+1 || status.Failure == nil || status.Failure.Source != "rss.sync" || status.Failure.Scope != "run" {
				t.Fatalf("after handoff failure %d: %+v", i+1, status)
			}
			if strings.Contains(status.Failure.Params["error"], "credential") {
				t.Fatal("persisted task issue exposed evaluator error with a credential")
			}
			delay := minutes * time.Minute
			if got := status.NextAt.Sub(status.FinishedAt); got != delay {
				t.Fatalf("after failure %d: retry waits %s, want %s", i+1, got, delay)
			}
			time.Sleep(delay - time.Millisecond)
			if got := int(handoffs.Load()); got != i+1 {
				t.Fatalf("retry ran early: got %d handoffs, want %d", got, i+1)
			}
			time.Sleep(time.Millisecond)
			synctest.Wait()
		}
		if len(batches) != 7 || polls != 7 {
			t.Fatalf("got %d handoffs and %d polls, want 7 of each", len(batches), polls)
		}
		for i, batch := range batches {
			want := revised
			if i == 0 {
				want = release
			}
			want.IndexerID = id
			if len(batch) != 1 || !reflect.DeepEqual(batch[0], want) {
				t.Fatalf("handoff %d did not receive the current release from indexer %d", i+1, id)
			}
		}
		status := syncStatus(t, manager)
		if next := status.FinishedAt.Truncate(15 * time.Minute).Add(15 * time.Minute); status.Failures != 0 || status.Failure != nil || !status.NextAt.Equal(next) {
			t.Fatalf("after successful handoff: %+v", status)
		}
		if !manager.Request("rss.sync") {
			t.Fatal("RSS is not registered for Run now")
		}
		synctest.Wait()
		if len(batches) != 7 || polls != 8 {
			t.Fatalf("after requesting an unchanged feed: got %d handoffs and %d polls, want 7 and 8", len(batches), polls)
		}
		if got := rssCallCount(t, pool, id); got != 8 {
			t.Fatalf("recorded %d RSS calls, want 8 including unchanged feed", got)
		}
	})
}

type evaluateFunc func(context.Context, []indexers.Release) error

func (f evaluateFunc) Evaluate(ctx context.Context, releases []indexers.Release) error {
	return f(ctx, releases)
}

type recentDriver struct {
	kind   indexers.Kind
	recent func(context.Context) ([]indexers.Release, error)
}

func (d recentDriver) Kind() indexers.Kind      { return d.kind }
func (recentDriver) MinInterval() time.Duration { return 0 }
func (recentDriver) MediaKinds() []indexers.MediaKind {
	return nil // Search eligibility is irrelevant to RSS.
}

func (d recentDriver) Open(json.RawMessage, json.RawMessage, *http.Client) (indexers.Session, error) {
	return d, nil
}

func (d recentDriver) Recent(ctx context.Context) ([]indexers.Release, error) { return d.recent(ctx) }

func (recentDriver) Search(context.Context, indexers.Query) ([]indexers.Release, error) {
	panic("RSS called Search")
}

func (recentDriver) Fetch(context.Context, indexers.Release) (indexers.Torrent, error) {
	panic("RSS called Fetch")
}

func newIndexers(t *testing.T, pool *pgxpool.Pool, drivers ...indexers.Driver) (*indexers.Indexers, *tasks.Manager) {
	t.Helper()
	cipher, err := secrets.New(make([]byte, 32))
	must(t, err)
	store := tasks.NewStore(pool)
	m := tasks.NewManager(store)
	return indexers.New(indexers.NewStore(pool, cipher), drivers, indexers.Clients{Direct: &http.Client{}, Solving: &http.Client{}}, store.Reporter("indexers.calls"), m), m
}

func configureIndexer(t *testing.T, pool *pgxpool.Pool, kind indexers.Kind, enabled, rss bool) int32 {
	t.Helper()
	var id int32
	must(t, pool.QueryRow(t.Context(), `UPDATE indexers SET enabled = $2, rss = $3 WHERE kind = $1 RETURNING id`, kind, enabled, rss).Scan(&id))
	return id
}

func startTasks(t *testing.T, m *tasks.Manager) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- m.Run(ctx) }()
	return func() {
		cancel()
		must(t, <-done)
	}
}

func syncStatus(t *testing.T, m *tasks.Manager) tasks.Status {
	t.Helper()
	statuses, err := m.List(t.Context())
	must(t, err)
	for _, status := range statuses {
		if status.Name == "rss.sync" {
			return status
		}
	}
	t.Fatal("RSS task not registered")
	return tasks.Status{}
}

func rssCallCount(t *testing.T, pool *pgxpool.Pool, id int32) int {
	t.Helper()
	var count int
	must(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM indexer_calls WHERE indexer_id = $1 AND kind = 'rss'`, id).Scan(&count))
	return count
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
