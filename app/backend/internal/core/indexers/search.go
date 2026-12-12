package indexers

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

// Tier selects which indexers participate in an automatic search.
type Tier int

// Search tiers.
const (
	Regular Tier = iota
	LastResort
)

// SearchKind distinguishes a background search from one requested by the operator.
type SearchKind int

// Search kinds.
const (
	Automatic SearchKind = iota
	Interactive
)

// Outcome reports what happened at one eligible source. A skip means it was in backoff.
type Outcome struct {
	IndexerID int32
	Failure   Failure
	Skipped   bool
	Elapsed   time.Duration
}

// SearchResult contains releases deduplicated by info hash and the per-source outcomes.
// A duplicate is kept from the highest-priority source and lists the others in AlsoListedBy.
type SearchResult struct {
	Releases []Release
	Outcomes []Outcome
}

// Progress observes a search. Its calls never overlap.
type Progress interface {
	// Searching lists the eligible sources before any is queried.
	Searching([]Config)
	// Searched reports each source that answered.
	Searched(Outcome)
}

const searchConcurrency = 5

// Search queries enabled sources that carry q.MediaKind. Interactive searches ignore tier and backoff.
// Source failures are outcomes; storage read failures are returned as errors. progress may be nil.
func (x *Indexers) Search(ctx context.Context, kind SearchKind, tier Tier, q Query, progress Progress) (SearchResult, error) {
	name := automaticSearch
	if kind == Interactive {
		name = interactiveSearch
	}
	req := request{kind: name, tier: tier, query: q}
	configs, err := x.store.List(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return SearchResult{}, ctx.Err()
		}
		return SearchResult{}, err
	}
	configs = slices.DeleteFunc(configs, func(config Config) bool {
		return !searchEligible(config, x.drivers[config.Kind], req)
	})
	if progress != nil {
		progress.Searching(configs)
	}

	replies := make([]reply, len(configs))
	readErrors := make([]error, len(configs))
	jobs := make(chan int)
	var wg sync.WaitGroup
	var reporting sync.Mutex
	for range min(len(configs), searchConcurrency) {
		wg.Go(func() {
			for i := range jobs {
				config := configs[i]
				result, err := x.call(ctx, config.ID, req)
				if errors.Is(err, errNotEligible) || errors.Is(err, ErrNotFound) {
					continue // the saved configuration changed after the list
				}
				if err != nil && result.Failure == "" && !result.Skipped {
					readErrors[i] = err
					continue
				}
				replies[i] = result
				if progress != nil {
					reporting.Lock()
					progress.Searched(result.Outcome)
					reporting.Unlock()
				}
			}
		})
	}
queue:
	for i := range configs {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break queue
		}
	}
	close(jobs)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return SearchResult{}, err
	}
	for _, err := range readErrors {
		if err != nil {
			return SearchResult{}, err
		}
	}
	result := mergeReplies(replies)
	if len(result.Outcomes) == 0 {
		return SearchResult{}, fmt.Errorf("%w: no eligible indexer", ErrPrecondition)
	}
	return result, nil
}

func searchEligible(config Config, driver Driver, req request) bool {
	return config.Enabled && driver != nil && slices.Contains(driver.MediaKinds(), req.query.MediaKind) &&
		(req.kind == interactiveSearch || config.LastResort == (req.tier == LastResort))
}

func mergeReplies(replies []reply) SearchResult {
	slices.SortFunc(replies, func(a, b reply) int {
		return cmp.Or(cmp.Compare(a.priority, b.priority), cmp.Compare(a.IndexerID, b.IndexerID))
	})
	var result SearchResult
	seen := make(map[string]int)
	for _, source := range replies {
		if source.IndexerID == 0 {
			continue
		}
		result.Outcomes = append(result.Outcomes, source.Outcome)
		for _, release := range source.releases {
			if hash := release.InfoHash; hash != "" {
				if i, duplicate := seen[hash]; duplicate {
					kept := &result.Releases[i]
					if kept.IndexerID != source.IndexerID && !slices.Contains(kept.AlsoListedBy, source.IndexerID) {
						kept.AlsoListedBy = append(kept.AlsoListedBy, source.IndexerID)
					}
					continue
				}
				seen[hash] = len(result.Releases)
			}
			result.Releases = append(result.Releases, release)
		}
	}
	return result
}
