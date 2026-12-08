// Package rss polls indexers' recent releases and offers one batch to grabbing.
package rss

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

// Evaluator applies grabbing's rules to a batch of new feed releases.
type Evaluator interface {
	Evaluate(ctx context.Context, releases []indexers.Release) error
}

type sources interface {
	RSSSources(context.Context) ([]indexers.RSSSource, error)
	Recent(context.Context, int32) ([]indexers.Release, error)
}

// Sync owns the in-memory snapshots of RSS feeds.
type Sync struct {
	sources   sources
	evaluator Evaluator
	snapshots map[int32]map[releaseKey]struct{}
}

type releaseKey struct {
	hash, details string
}

// New registers the RSS job before the task manager starts.
func New(domain *indexers.Indexers, evaluator Evaluator, manager *tasks.Manager) *Sync {
	job := &Sync{sources: domain, evaluator: evaluator}
	manager.Register(tasks.Job{
		Name:     "rss.sync",
		Schedule: "*/15 * * * *",
		Backoff:  retryDelay,
		Run: func(ctx context.Context, _ *tasks.Report) error {
			return job.run(ctx)
		},
	})
	return job
}

func retryDelay(failures int) time.Duration {
	if failures >= 5 {
		return time.Hour
	}
	return 5 * time.Minute << (failures - 1)
}

func (s *Sync) run(ctx context.Context) error {
	sources, err := s.sources.RSSSources(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return errors.New("rss: could not list sources")
	}
	// Work through deltas in priority order, so the first new release with a hash wins.
	slices.SortFunc(sources, func(a, b indexers.RSSSource) int {
		return cmp.Or(cmp.Compare(a.Priority, b.Priority), cmp.Compare(a.ID, b.ID))
	})
	polls := s.poll(ctx, sources)
	if err := ctx.Err(); err != nil {
		return err
	}

	var batch []indexers.Release
	seenHashes := make(map[string]struct{})
	next := make(map[int32]map[releaseKey]struct{}, len(sources))
	for i, source := range sources {
		previous := s.snapshots[source.ID]
		if !polls[i].ok {
			next[source.ID] = previous
			continue
		}
		current := make(map[releaseKey]struct{})
		next[source.ID] = current
		for _, release := range polls[i].releases {
			key := releaseKey{hash: strings.ToLower(strings.TrimSpace(release.InfoHash))}
			if key.hash == "" {
				key.details = release.DetailsURL
			}
			if key != (releaseKey{}) {
				current[key] = struct{}{}
				if _, seen := previous[key]; seen {
					continue
				}
			}
			if key.hash != "" {
				if _, seen := seenHashes[key.hash]; seen {
					continue
				}
				seenHashes[key.hash] = struct{}{}
			}
			batch = append(batch, release)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(batch) != 0 {
		err := s.evaluator.Evaluate(ctx, batch)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			// The task manager logs errors and writes them to issues. Evaluator errors
			// may include release URLs with credentials, so don't propagate the cause.
			return errors.New("rss: grabbing did not accept the batch")
		}
	}
	s.snapshots = next
	return nil
}

const pollConcurrency = 5

type pollResult struct {
	releases []indexers.Release
	ok       bool
}

func (s *Sync) poll(ctx context.Context, sources []indexers.RSSSource) []pollResult {
	results := make([]pollResult, len(sources))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(len(sources), pollConcurrency) {
		wg.Go(func() {
			for i := range jobs {
				releases, err := s.sources.Recent(ctx, sources[i].ID)
				if err == nil {
					results[i] = pollResult{releases: releases, ok: true}
				}
			}
		})
	}
queue:
	for i := range sources {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break queue
		}
	}
	close(jobs)
	wg.Wait()
	return results
}
