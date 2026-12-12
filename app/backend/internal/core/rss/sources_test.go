package rss

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
)

// This boundary lets the tests stop a poll inside Recent without depending on
// the indexers domain's request deadlines, backoff or database writes.
type feedSources struct {
	list   func() ([]indexers.RSSSource, error)
	recent func(context.Context, int32) ([]indexers.Release, error)
}

func (s feedSources) RSSSources(context.Context) ([]indexers.RSSSource, error) { return s.list() }
func (s feedSources) Recent(ctx context.Context, id int32) ([]indexers.Release, error) {
	return s.recent(ctx, id)
}

func TestSyncWaitsForEveryPollWithAtMostFiveInFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := make(chan int32, 6)
		allowFinish := make(chan struct{})
		listCalls := 0
		src := feedSources{
			list: func() ([]indexers.RSSSource, error) {
				listCalls++
				return []indexers.RSSSource{{ID: 6}, {ID: 5}, {ID: 4}, {ID: 3}, {ID: 2}, {ID: 1}}, nil
			},
			recent: func(_ context.Context, id int32) ([]indexers.Release, error) {
				started <- id
				<-allowFinish
				return []indexers.Release{{IndexerID: id, DetailsURL: "https://tracker.invalid/release"}}, nil
			},
		}
		var batches [][]indexers.Release
		job := &Sync{sources: src, evaluator: evaluateFunc(func(_ context.Context, batch []indexers.Release) error {
			batches = append(batches, batch)
			return nil
		})}
		done := make(chan error, 1)
		go func() { done <- job.run(t.Context()) }()
		synctest.Wait()
		inFlight, handoffs := len(started), len(batches)
		close(allowFinish)
		must(t, <-done)
		if inFlight != 5 || handoffs != 0 {
			t.Fatalf("before unblocking polls: %d in flight and %d handoffs, want 5 and 0", inFlight, handoffs)
		}
		if listCalls != 1 || len(started) != 6 || len(batches) != 1 || len(batches[0]) != 6 {
			t.Fatalf("got %d source listings, %d polls, and handoffs %v; want one listing and poll and release per source", listCalls, len(started), batches)
		}
		var got []int32
		for _, release := range batches[0] {
			got = append(got, release.IndexerID)
		}
		slices.Sort(got)
		if !slices.Equal(got, []int32{1, 2, 3, 4, 5, 6}) {
			t.Fatalf("handed off releases from %v, want all sources", got)
		}
	})
}

func TestSyncDeduplicatesByPriorityThenID(t *testing.T) {
	for _, tc := range []struct {
		name    string
		sources []indexers.RSSSource
		want    int32
	}{
		{"better priority wins despite higher ID", []indexers.RSSSource{{ID: 2, Priority: 20}, {ID: 9, Priority: 10}}, 9},
		{"lower ID breaks priority tie", []indexers.RSSSource{{ID: 9, Priority: 10}, {ID: 2, Priority: 10}}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var batches [][]indexers.Release
			job := &Sync{
				sources: feedSources{
					list: func() ([]indexers.RSSSource, error) { return tc.sources, nil },
					recent: func(_ context.Context, id int32) ([]indexers.Release, error) {
						return []indexers.Release{{IndexerID: id, InfoHash: strings.Repeat("a", 40), DetailsURL: "https://tracker.invalid/release"}}, nil
					},
				},
				evaluator: evaluateFunc(func(_ context.Context, batch []indexers.Release) error {
					batches = append(batches, batch)
					return nil
				}),
			}
			must(t, job.run(t.Context()))
			if len(batches) != 1 || len(batches[0]) != 1 || batches[0][0].IndexerID != tc.want {
				t.Fatalf("handoffs = %v, want one batch with the release from indexer %d", batches, tc.want)
			}
		})
	}
}

func TestSyncDoesNotCommitASnapshotAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	release := indexers.Release{IndexerID: 1, DetailsURL: "https://tracker.invalid/new"}
	var batches [][]indexers.Release
	job := &Sync{
		sources: feedSources{
			list:   func() ([]indexers.RSSSource, error) { return []indexers.RSSSource{{ID: 1}}, nil },
			recent: func(context.Context, int32) ([]indexers.Release, error) { return []indexers.Release{release}, nil },
		},
		evaluator: evaluateFunc(func(_ context.Context, batch []indexers.Release) error {
			batches = append(batches, batch)
			cancel() // grabbing can finish successfully while the run is ending
			return nil
		}),
	}
	if err := job.run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled run returned %v, want context cancellation", err)
	}
	must(t, job.run(t.Context()))
	if len(batches) != 2 || !reflect.DeepEqual(batches[0], []indexers.Release{release}) || !reflect.DeepEqual(batches[1], []indexers.Release{release}) {
		t.Fatalf("handoffs = %v, want the release offered again after cancelling", batches)
	}
}

func TestSyncFailsWhenSourcesCannotBeListed(t *testing.T) {
	lists := 0
	job := &Sync{
		sources: feedSources{
			list: func() ([]indexers.RSSSource, error) {
				lists++
				return nil, errors.New("source listing unavailable")
			},
			recent: func(context.Context, int32) ([]indexers.Release, error) {
				t.Error("polled before successfully listing the sources")
				return nil, nil
			},
		},
		evaluator: evaluateFunc(func(context.Context, []indexers.Release) error {
			t.Fatal("handed off without a successful source listing")
			return nil
		}),
	}
	if err := job.run(t.Context()); err == nil || lists != 1 {
		t.Fatalf("run listed sources %d times and returned %v; want one failed listing to fail the run", lists, err)
	}
}
