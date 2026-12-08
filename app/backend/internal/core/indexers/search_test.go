package indexers_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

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
	preferred := fixture.enabled(t, indexers.Knaben)
	other := fixture.enabled(t, indexers.LimeTorrents)
	unavailable := fixture.enabled(t, indexers.Nyaa)
	fallback := fixture.enabled(t, indexers.YggReborn)
	fixture.enabled(t, indexers.EZTV) // not eligible for movies
	const hash = "0123456789abcdef0123456789abcdef01234567"
	duplicate := []indexers.Release{{InfoHash: hash, Magnet: "magnet:?xt=urn:btih:" + hash}, {DetailsURL: "https://example.test/one"}}
	var drivers []indexers.Driver
	for _, kind := range []indexers.Kind{indexers.Knaben, indexers.LimeTorrents, indexers.Nyaa, indexers.YggReborn, indexers.EZTV} {
		media := []indexers.MediaKind{indexers.Movie}
		if kind == indexers.EZTV {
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
	regular, err := domain.Search(t.Context(), indexers.Automatic, indexers.Regular, query)
	must(t, err)
	if got := outcomesByID(regular); len(got) != 3 || got[preferred.ID] != "" || got[other.ID] != "" || got[unavailable.ID] != indexers.Unreachable {
		t.Fatalf("regular outcomes = %v", got)
	}
	if len(regular.Releases) != 3 {
		t.Fatalf("releases = %+v; want one hash match and both releases without hashes", regular.Releases)
	}
	for _, r := range regular.Releases {
		if r.InfoHash == hash && r.IndexerID != preferred.ID {
			t.Errorf("duplicate kept indexer %d; want %d", r.IndexerID, preferred.ID)
		}
	}
	var rows int
	must(t, fixture.pool.QueryRow(t.Context(), `SELECT count(*) FROM indexer_calls WHERE kind = 'automatic_search' AND query = $1 AND (
		(indexer_id IN ($2, $3) AND failure IS NULL AND result_count = 2)
		OR (indexer_id = $4 AND failure = 'unreachable' AND result_count IS NULL))`, query.Titles[0], preferred.ID, other.ID, unavailable.ID).Scan(&rows))
	if rows != 3 || fixture.callCount(t) != 3 {
		t.Fatalf("persisted %d matching search rows, %d total; want 3 of 3", rows, fixture.callCount(t))
	}
	last, err := domain.Search(t.Context(), indexers.Automatic, indexers.LastResort, query)
	must(t, err)
	if len(last.Outcomes) != 1 || last.Outcomes[0].IndexerID != fallback.ID || len(last.Releases) != 1 || last.Releases[0].IndexerID != fallback.ID {
		t.Errorf("last-resort result = %+v; want only indexer %d", last, fallback.ID)
	}
	interactive, err := domain.Search(t.Context(), indexers.Interactive, indexers.LastResort, query)
	must(t, err)
	if got := outcomesByID(interactive); len(got) != 4 || got[unavailable.ID] != indexers.Unreachable {
		t.Errorf("interactive outcomes = %v; want both tiers and the recorded failure", got)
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
			search, err := domain.Search(t.Context(), indexers.Automatic, indexers.Regular, indexers.Query{MediaKind: indexers.Movie})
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
