package indexers_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
)

type stubDriver struct {
	kind     indexers.Kind
	media    []indexers.MediaKind
	interval time.Duration
	open     func(json.RawMessage, json.RawMessage, *http.Client) (indexers.Session, error)
}

func (fallback stubDriver) Kind() indexers.Kind              { return fallback.kind }
func (fallback stubDriver) MinInterval() time.Duration       { return fallback.interval }
func (fallback stubDriver) MediaKinds() []indexers.MediaKind { return fallback.media }
func (fallback stubDriver) Open(settings, secrets json.RawMessage, client *http.Client) (indexers.Session, error) {
	return fallback.open(settings, secrets, client)
}

type stubSession struct {
	search func(context.Context, indexers.Query) ([]indexers.Release, error)
	recent func(context.Context) ([]indexers.Release, error)
	fetch  func(context.Context, indexers.Release) (indexers.Torrent, error)
}

func (s stubSession) Search(ctx context.Context, query indexers.Query) ([]indexers.Release, error) {
	return s.search(ctx, query)
}

func (s stubSession) Recent(ctx context.Context) ([]indexers.Release, error) { return s.recent(ctx) }

func (s stubSession) Fetch(ctx context.Context, r indexers.Release) (indexers.Torrent, error) {
	return s.fetch(ctx, r)
}

func TestSearchSelectsEligibleSourcesAndRecordsPartialResults(t *testing.T) {
	fixture := newIndexersFixture(t)
	other := fixture.enabled(t, indexers.EZTV)
	var preferredID int32
	must(t, fixture.pool.QueryRow(t.Context(), `INSERT INTO indexers (name, kind, enabled) VALUES ('Preferred feed', 'torznab', true) RETURNING id`).Scan(&preferredID))
	unavailable := fixture.enabled(t, indexers.Nyaa)
	fallback := fixture.enabled(t, indexers.YggReborn)
	fixture.enabled(t, indexers.LimeTorrents) // not eligible for movies
	const hash = "0123456789abcdef0123456789abcdef01234567"
	duplicate := []indexers.Release{{InfoHash: hash, Magnet: "magnet:?xt=urn:btih:" + hash}, {DetailsURL: "https://example.test/one"}}
	var drivers []indexers.Driver
	for _, kind := range []indexers.Kind{indexers.Torznab, indexers.EZTV, indexers.Nyaa, indexers.YggReborn, indexers.LimeTorrents} {
		media := []indexers.MediaKind{indexers.Movie}
		if kind == indexers.LimeTorrents {
			media = []indexers.MediaKind{indexers.Series}
		}
		drivers = append(drivers, stubDriver{kind: kind, media: media, open: func(_, _ json.RawMessage, _ *http.Client) (indexers.Session, error) {
			return stubSession{search: func(_ context.Context, _ indexers.Query) ([]indexers.Release, error) {
				switch kind {
				case indexers.Nyaa:
					return nil, &indexers.Error{Failure: indexers.Unreachable, Err: errors.New("host down")}
				case indexers.YggReborn:
					return []indexers.Release{{DetailsURL: "https://example.test/last-resort"}}, nil
				default:
					return duplicate, nil
				}
			}}, nil
		}})
	}
	domain := fixture.new(drivers...)
	query := indexers.Query{MediaKind: indexers.Movie, Titles: []string{"A searchable movie"}}
	regular, err := domain.Search(t.Context(), indexers.Automatic, indexers.Regular, query, nil)
	must(t, err)
	if got := outcomesByID(regular); len(got) != 3 || got[preferredID] != "" || got[other.ID] != "" || got[unavailable.ID] != indexers.Unreachable {
		t.Fatalf("regular outcomes = %v", got)
	}
	if len(regular.Releases) != 3 {
		t.Fatalf("releases = %+v; want one hash match and both releases without hashes", regular.Releases)
	}
	for _, r := range regular.Releases {
		if r.InfoHash == hash && (r.IndexerID != preferredID || !slices.Equal(r.AlsoListedBy, []int32{other.ID})) {
			t.Errorf("duplicate kept indexer %d also listed by %v; want higher-priority indexer %d also listed by %d", r.IndexerID, r.AlsoListedBy, preferredID, other.ID)
		}
	}
	var rows int
	must(t, fixture.pool.QueryRow(t.Context(), `SELECT count(*) FROM indexer_calls WHERE kind = 'automatic_search' AND query = $1 AND (
		(indexer_id IN ($2, $3) AND failure IS NULL AND result_count = 2)
		OR (indexer_id = $4 AND failure = 'unreachable' AND result_count IS NULL))`, query.Titles[0], preferredID, other.ID, unavailable.ID).Scan(&rows))
	if rows != 3 || fixture.callCount(t) != 3 {
		t.Fatalf("persisted %d matching search rows, %d total; want 3 of 3", rows, fixture.callCount(t))
	}
	last, err := domain.Search(t.Context(), indexers.Automatic, indexers.LastResort, query, nil)
	must(t, err)
	if len(last.Outcomes) != 1 || last.Outcomes[0].IndexerID != fallback.ID || len(last.Releases) != 1 || last.Releases[0].IndexerID != fallback.ID {
		t.Errorf("last-resort result = %+v; want only indexer %d", last, fallback.ID)
	}
	progress := &progressRecorder{searched: make(map[int32]indexers.Failure)}
	interactive, err := domain.Search(t.Context(), indexers.Interactive, indexers.LastResort, query, progress)
	must(t, err)
	if got := outcomesByID(interactive); len(got) != 4 || got[unavailable.ID] != indexers.Unreachable {
		t.Errorf("interactive outcomes = %v; want both tiers and the recorded failure", got)
	}
	slices.Sort(progress.searching)
	want := []int32{other.ID, preferredID, unavailable.ID, fallback.ID}
	slices.Sort(want)
	if !slices.Equal(progress.searching, want) || !maps.Equal(progress.searched, outcomesByID(interactive)) {
		t.Errorf("progress listed %v and reported %v; want %v and the outcomes", progress.searching, progress.searched, want)
	}
}

type progressRecorder struct {
	searching []int32
	searched  map[int32]indexers.Failure
}

func (p *progressRecorder) Searching(configs []indexers.Config) {
	for _, config := range configs {
		p.searching = append(p.searching, config.ID)
	}
}

func (p *progressRecorder) Searched(outcome indexers.Outcome) {
	p.searched[outcome.IndexerID] = outcome.Failure
}

func TestSearchReturnsStorageReadFailuresWithoutMarkingSourceUnhealthy(t *testing.T) {
	for _, stage := range []string{"config", "credentials"} {
		t.Run(stage, func(t *testing.T) {
			fixture := newIndexersFixture(t)
			row := fixture.enabled(t, indexers.YggReborn)
			// Fail only the chosen read: List and the health/history queries must still work.
			_, err := fixture.pool.Exec(t.Context(), `
				ALTER TABLE indexers RENAME TO saved_indexers;
				CREATE TABLE failed_read (stage text);
				CREATE FUNCTION allow_indexer_read() RETURNS boolean LANGUAGE plpgsql AS $$
				BEGIN
					IF EXISTS (SELECT FROM failed_read WHERE
						(stage = 'config' AND current_query() LIKE '%AS has_secret%WHERE id =%') OR
						(stage = 'credentials' AND current_query() LIKE '%SELECT secrets FROM indexers WHERE id =%')) THEN
						RAISE EXCEPTION 'test read failure' USING ERRCODE = '40001';
					END IF;
					RETURN true;
				END;
				$$;
				CREATE VIEW indexers AS SELECT * FROM saved_indexers WHERE allow_indexer_read();`)
			must(t, err)
			_, err = fixture.pool.Exec(t.Context(), `INSERT INTO failed_read VALUES ($1)`, stage)
			must(t, err)

			domain := fixture.new(driverWithSession(indexers.YggReborn, stubSession{search: func(context.Context, indexers.Query) ([]indexers.Release, error) {
				return nil, errors.New("driver unexpectedly called during storage failure")
			}}))
			result, err := domain.Search(t.Context(), indexers.Automatic, indexers.LastResort, indexers.Query{MediaKind: indexers.Movie}, nil)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "40001" || len(result.Outcomes) != 0 {
				t.Errorf("search = %+v, %v; want the storage error and no site outcome", result, err)
			}
			fixture.expectIssue(t, row.ID, "", "")
			if calls, cfg := fixture.callCount(t), fixture.config(t, domain, row.ID); calls != 0 || !cfg.BackoffUntil.IsZero() {
				t.Errorf("storage error left %d call rows and backoff until %v", calls, cfg.BackoffUntil)
			}
		})
	}
}

func outcomesByID(result indexers.SearchResult) map[int32]indexers.Failure {
	got := make(map[int32]indexers.Failure)
	for _, outcome := range result.Outcomes {
		got[outcome.IndexerID] = outcome.Failure
	}
	return got
}

func TestSearchHasAtMostFiveRequestsInFlightAndBreaksPriorityTiesByID(t *testing.T) {
	fixture := newIndexersFixture(t)
	var lowest int32
	for i := range 7 {
		var id int32
		must(t, fixture.pool.QueryRow(t.Context(), `INSERT INTO indexers (name, kind, enabled) VALUES ($1, 'torznab', true) RETURNING id`, fmt.Sprintf("Feed %d", i)).Scan(&id))
		if i == 0 {
			lowest = id
		}
	}
	fixture.warmPool(t, 7)
	synctest.Test(t, func(t *testing.T) {
		started := make(chan struct{}, 7)
		release := make(chan struct{})
		domain := fixture.new(driverWithSession(indexers.Torznab, stubSession{search: func(ctx context.Context, _ indexers.Query) ([]indexers.Release, error) {
			started <- struct{}{}
			select {
			case <-release:
				return []indexers.Release{{InfoHash: "0123456789abcdef0123456789abcdef01234567", DetailsURL: "https://example.test/one"}}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}}))
		type result struct {
			indexers.SearchResult
			err error
		}
		done := make(chan result, 1)
		go func() {
			search, err := domain.Search(t.Context(), indexers.Automatic, indexers.Regular, indexers.Query{MediaKind: indexers.Movie}, nil)
			done <- result{search, err}
		}()
		synctest.Wait()
		active := len(started)
		close(release)
		got := <-done
		if active != 5 {
			t.Errorf("first batch began %d concurrent requests; want exactly 5", active)
		}
		must(t, got.err)
		if len(got.Outcomes) != 7 || len(started) != 7 {
			t.Errorf("completed %d requests and %d outcomes; want 7 of each", len(started), len(got.Outcomes))
		}
		if len(got.Releases) != 1 || got.Releases[0].IndexerID != lowest {
			t.Errorf("priority tie kept %+v; want one release from %d", got.Releases, lowest)
		}
	})
}
