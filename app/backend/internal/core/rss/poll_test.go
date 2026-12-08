package rss

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
)

func TestSyncBatchesEligibleFeedsBeforeChoosingByPriority(t *testing.T) {
	pool := newPool(t)
	aID := configureIndexer(t, pool, indexers.Knaben, true, true)
	bID := configureIndexer(t, pool, indexers.EZTV, true, true)
	disabled := configureIndexer(t, pool, indexers.Nyaa, false, true)
	withoutRSS := configureIndexer(t, pool, indexers.LimeTorrents, true, false)

	synctest.Test(t, func(t *testing.T) {
		hash := strings.Repeat("a", 40)
		aRelease := indexers.Release{Title: "A", InfoHash: hash, DetailsURL: "https://a.invalid/h"}
		bRelease := indexers.Release{Title: "B", InfoHash: strings.ToUpper(hash), DetailsURL: "https://b.invalid/h"}
		detailsOnly := indexers.Release{Title: "No hash", DetailsURL: "https://a.invalid/no-hash"}
		feedA := []indexers.Release{aRelease}
		bAnswered := make(chan struct{})
		var aWaitedForB atomic.Bool
		var ineligiblePolls atomic.Int32
		ineligible := func(context.Context) ([]indexers.Release, error) {
			ineligiblePolls.Add(1)
			return nil, nil
		}
		domain, manager := newIndexers(t, pool,
			recentDriver{indexers.Knaben, func(ctx context.Context) ([]indexers.Release, error) {
				select {
				case <-bAnswered:
					aWaitedForB.Store(true)
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				return feedA, nil
			}},
			recentDriver{indexers.EZTV, func(context.Context) ([]indexers.Release, error) {
				select {
				case <-bAnswered:
				default:
					close(bAnswered)
				}
				return []indexers.Release{bRelease}, nil
			}},
			recentDriver{indexers.Nyaa, ineligible},
			recentDriver{indexers.LimeTorrents, ineligible},
		)
		var batches [][]indexers.Release
		job := New(domain, evaluateFunc(func(_ context.Context, batch []indexers.Release) error {
			batches = append(batches, batch)
			return nil
		}), manager)

		must(t, job.run(t.Context()))
		if !aWaitedForB.Load() {
			t.Fatal("A did not get to finish after B answered")
		}
		if len(batches) != 1 || len(batches[0]) != 1 || batches[0][0].IndexerID != aID {
			t.Fatalf("first handoff = %v; want one release from priority-10 indexer %d", batches, aID)
		}
		feedA = append(feedA, detailsOnly)
		must(t, job.run(t.Context()))
		if len(batches) != 2 || len(batches[1]) != 1 || batches[1][0].DetailsURL != detailsOnly.DetailsURL {
			t.Fatalf("handoffs after adding details-only release = %v", batches)
		}
		must(t, job.run(t.Context()))
		if len(batches) != 2 {
			t.Fatalf("got %d handoffs including unchanged feeds, want 2", len(batches))
		}
		if got := ineligiblePolls.Load(); got != 0 {
			t.Fatalf("polled %d ineligible feeds", got)
		}
		if aCalls, bCalls := rssCallCount(t, pool, aID), rssCallCount(t, pool, bID); aCalls != 3 || bCalls != 3 {
			t.Fatalf("recorded RSS calls: A=%d B=%d, want 3 each", aCalls, bCalls)
		}
		if disabledCalls, noRSSCalls := rssCallCount(t, pool, disabled), rssCallCount(t, pool, withoutRSS); disabledCalls != 0 || noRSSCalls != 0 {
			t.Fatalf("recorded RSS calls for ineligible feeds: disabled=%d RSS off=%d", disabledCalls, noRSSCalls)
		}
	})
}

func TestSyncRetainsSnapshotsForFailedAndSkippedPolls(t *testing.T) {
	pool := newPool(t)
	_ = configureIndexer(t, pool, indexers.Knaben, true, true)
	bID := configureIndexer(t, pool, indexers.EZTV, true, true)
	synctest.Test(t, func(t *testing.T) {
		aRelease := indexers.Release{DetailsURL: "https://a.invalid/old"}
		bRelease := indexers.Release{DetailsURL: "https://b.invalid/old"}
		newRelease := indexers.Release{DetailsURL: "https://a.invalid/new"}
		feedA := []indexers.Release{aRelease}
		failB := false
		var bPolls int
		domain, manager := newIndexers(t, pool,
			recentDriver{indexers.Knaben, func(context.Context) ([]indexers.Release, error) { return feedA, nil }},
			recentDriver{indexers.EZTV, func(context.Context) ([]indexers.Release, error) {
				bPolls++
				if failB {
					return nil, &indexers.Error{Failure: indexers.Unreachable}
				}
				return []indexers.Release{bRelease}, nil
			}},
		)
		var batches [][]indexers.Release
		job := New(domain, evaluateFunc(func(_ context.Context, batch []indexers.Release) error {
			batches = append(batches, batch)
			return nil
		}), manager)
		must(t, job.run(t.Context()))
		if len(batches) != 1 || len(batches[0]) != 2 {
			t.Fatalf("initial handoffs = %v, want one batch with both releases", batches)
		}
		failB = true
		feedA = append(feedA, newRelease)
		must(t, job.run(t.Context()))
		if len(batches) != 2 || len(batches[1]) != 1 || batches[1][0].DetailsURL != newRelease.DetailsURL {
			t.Fatalf("handoffs after B failed = %v, want A's new release", batches)
		}
		failB = false
		must(t, job.run(t.Context()))
		if bCalls := rssCallCount(t, pool, bID); bCalls != 2 || bPolls != 2 {
			t.Fatalf("B in backoff: %d records, %d polls; want two each from attempts before backoff", bCalls, bPolls)
		}
		time.Sleep(5 * time.Minute)
		must(t, job.run(t.Context()))
		if bPolls != 3 || len(batches) != 2 {
			t.Fatalf("after B recovered: %d polls and %d handoffs, want 3 and 2", bPolls, len(batches))
		}
	})
}

func TestSyncReoffersATorrentURLWithoutAHashOrDetailsURL(t *testing.T) {
	pool := newPool(t)
	configureIndexer(t, pool, indexers.Knaben, true, true)
	release := indexers.Release{TorrentURL: "https://tracker.invalid/download"}
	domain, manager := newIndexers(t, pool, recentDriver{indexers.Knaben, func(context.Context) ([]indexers.Release, error) {
		return []indexers.Release{release}, nil
	}})
	var batches [][]indexers.Release
	job := New(domain, evaluateFunc(func(_ context.Context, batch []indexers.Release) error {
		batches = append(batches, batch)
		return nil
	}), manager)
	must(t, job.run(t.Context()))
	must(t, job.run(t.Context()))
	if len(batches) != 2 || len(batches[0]) != 1 || len(batches[1]) != 1 || batches[1][0].TorrentURL != release.TorrentURL {
		t.Fatalf("handoffs = %v, want the keyless release on each poll", batches)
	}
}

func TestSyncForgetsReleasesWhenAFeedEmptiesOrBecomesIneligible(t *testing.T) {
	pool := newPool(t)
	configureIndexer(t, pool, indexers.Knaben, true, true)
	release := indexers.Release{DetailsURL: "https://tracker.invalid/details"}
	feed := []indexers.Release{release}
	domain, manager := newIndexers(t, pool, recentDriver{indexers.Knaben, func(context.Context) ([]indexers.Release, error) {
		return feed, nil
	}})
	var batches [][]indexers.Release
	job := New(domain, evaluateFunc(func(_ context.Context, batch []indexers.Release) error {
		batches = append(batches, batch)
		return nil
	}), manager)
	must(t, job.run(t.Context()))
	feed = nil
	must(t, job.run(t.Context()))
	if len(batches) != 1 {
		t.Fatalf("handoffs after empty feed = %v, want just the initial release", batches)
	}
	feed = []indexers.Release{release}
	must(t, job.run(t.Context()))
	if len(batches) != 2 || len(batches[1]) != 1 || batches[1][0].DetailsURL != release.DetailsURL {
		t.Fatalf("handoffs after release reappeared = %v, want the release again", batches)
	}
	configureIndexer(t, pool, indexers.Knaben, true, false)
	must(t, job.run(t.Context()))
	if len(batches) != 2 {
		t.Fatalf("handoffs with RSS disabled = %v, want no further handoffs", batches)
	}
	configureIndexer(t, pool, indexers.Knaben, true, true)
	must(t, job.run(t.Context()))
	if len(batches) != 3 || len(batches[2]) != 1 || batches[2][0].DetailsURL != release.DetailsURL {
		t.Fatalf("handoffs after source returned = %v, want the release again", batches)
	}
}
