package providers

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
)

const searchConcurrency = 5

// ErrUnavailable distinguishes an unregistered driver from an empty search result.
var ErrUnavailable = errors.New("subtitle provider search is not available")

// Candidates ranks compatible, non-blocklisted results. One failed provider never discards
// another provider's results. Local storage failures are returned rather than treated as no hits.
func (p *Providers) Candidates(ctx context.Context, query Query) ([]Candidate, error) {
	accounts, err := p.store.list(ctx)
	if err != nil {
		return nil, err
	}
	accounts = slices.DeleteFunc(accounts, func(config Config) bool {
		return !searchEligible(config, p.drivers[config.Kind], query)
	})
	for _, account := range accounts {
		if p.drivers[account.Kind] == nil {
			return nil, ErrUnavailable
		}
	}
	kind := automaticSearch
	if query.Interactive {
		kind = interactiveSearch
	}
	results := make([]callResult, len(accounts))
	localErrors := make([]error, len(accounts))
	jobs := make(chan int)
	var workers sync.WaitGroup
	for range min(searchConcurrency, len(accounts)) {
		workers.Go(func() {
			for idx := range jobs {
				result, err := p.call(ctx, accounts[idx].ID, callRequest{kind: kind, query: query})
				var failure *Error
				if !errors.As(err, &failure) {
					results[idx], localErrors[idx] = result, err
				}
			}
		})
	}
queue:
	for idx := range accounts {
		select {
		case jobs <- idx:
		case <-ctx.Done():
			break queue
		}
	}
	close(jobs)
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, err := range localErrors {
		if err != nil {
			return nil, err
		}
	}
	return p.rank(ctx, query, results)
}

type rankedCandidate struct {
	Candidate
	priority int32
	score    int
}

type candidateKey struct {
	kind Kind
	id   string
}

func (p *Providers) rank(ctx context.Context, query Query, results []callResult) ([]Candidate, error) {
	var ranked []rankedCandidate
	keys := make(map[candidateKey]struct{})
	for _, result := range results {
		for _, candidate := range result.candidates {
			if candidate.ID == "" || candidate.Language != query.Language || candidate.Forced != query.Forced {
				continue
			}
			ranked = append(ranked, rankedCandidate{Candidate: candidate, priority: result.config.Priority})
			keys[candidateKey{candidate.Kind, candidate.ID}] = struct{}{}
		}
	}
	blocked, err := p.store.blockedKeys(ctx, keys)
	if err != nil {
		return nil, err
	}
	ranked = slices.DeleteFunc(ranked, func(candidate rankedCandidate) bool {
		return blocked[candidateKey{candidate.Kind, candidate.ID}]
	})
	scene := releaseFields(query.MediaKind, query.SceneName)
	for idx := range ranked {
		ranked[idx].score = scene.score(query.MediaKind, ranked[idx].Candidate)
	}
	slices.SortStableFunc(ranked, func(first, second rankedCandidate) int {
		if first.HashMatch != second.HashMatch {
			if first.HashMatch {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(second.score, first.score), cmp.Compare(first.priority, second.priority), cmp.Compare(first.ProviderID, second.ProviderID))
	})
	var candidates []Candidate
	for _, result := range ranked {
		candidates = append(candidates, result.Candidate)
	}
	return candidates, nil
}

func (s *Store) blockedKeys(ctx context.Context, keys map[candidateKey]struct{}) (map[candidateKey]bool, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	kinds, ids := make([]string, 0, len(keys)), make([]string, 0, len(keys))
	for key := range keys {
		kinds = append(kinds, string(key.kind))
		ids = append(ids, key.id)
	}
	rows, err := s.pool.Query(ctx, `SELECT b.provider::text, b.provider_subtitle_id FROM subtitle_blocklist b
		JOIN unnest($1::text[], $2::text[]) AS wanted(kind, id)
		ON b.provider = wanted.kind::subtitle_provider_kind AND b.provider_subtitle_id = wanted.id`, kinds, ids)
	if err != nil {
		return nil, storageError(ctx, "read subtitle blocklist", err)
	}
	defer rows.Close()
	blocked := make(map[candidateKey]bool)
	for rows.Next() {
		var key candidateKey
		if err := rows.Scan(&key.kind, &key.id); err != nil {
			return nil, storageError(ctx, "read subtitle blocklist", err)
		}
		blocked[key] = true
	}
	return blocked, storageError(ctx, "read subtitle blocklist", rows.Err())
}

type releaseEvidence struct {
	group              string
	source, resolution int
}

func releaseFields(kind MediaKind, name string) releaseEvidence {
	if name == "" {
		return releaseEvidence{}
	}
	if kind == Movie {
		if info, ok := parser.ParseMovie(name); ok {
			return releaseEvidence{info.ReleaseGroup, info.Quality.Source, info.Quality.Resolution}
		}
	} else if info, ok := parser.ParseEpisode(name); ok {
		return releaseEvidence{info.ReleaseGroup, info.Quality.Source, info.Quality.Resolution}
	}
	return releaseEvidence{}
}

func (scene releaseEvidence) score(media MediaKind, candidate Candidate) int {
	if candidate.Kind == Gestdown {
		if scene.group != "" && versionMatchesGroup(candidate.ReleaseName, scene.group) {
			return 1
		}
		return 0
	}
	if scene == (releaseEvidence{}) {
		return 0
	}
	other := releaseFields(media, candidate.ReleaseName)
	var score int
	if scene.group != "" && strings.EqualFold(scene.group, other.group) {
		score++
	}
	if scene.source != 0 && scene.source == other.source {
		score++
	}
	if scene.resolution != 0 && scene.resolution == other.resolution {
		score++
	}
	return score
}

func versionMatchesGroup(versions, group string) bool {
	for version := range strings.SplitSeq(versions, ",") {
		version = strings.TrimSpace(version)
		if strings.EqualFold(version, group) {
			return true
		}
		for idx, char := range version {
			if (char == ' ' || char == '.' || char == '_' || char == '-') && strings.EqualFold(version[idx+1:], group) {
				return true
			}
		}
	}
	return false
}
