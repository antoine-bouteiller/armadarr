package providers

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/providers/internal/sqlc"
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
	hash  bool
	score int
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
			ranked = append(ranked, rankedCandidate{Candidate: candidate})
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
		ranked[idx].score, ranked[idx].hash = scene.rate(query.MediaKind, ranked[idx].Candidate)
	}
	slices.SortStableFunc(ranked, func(first, second rankedCandidate) int {
		if first.hash != second.hash {
			if first.hash {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(second.score, first.score), cmp.Compare(driverPriority(first.Kind), driverPriority(second.Kind)))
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
	rows, err := s.queries.BlockedSubtitles(ctx, sqlc.BlockedSubtitlesParams{Kinds: kinds, UpstreamIds: ids})
	if err != nil {
		return nil, storageError(ctx, "read subtitle blocklist", err)
	}
	blocked := make(map[candidateKey]bool, len(rows))
	for _, row := range rows {
		blocked[candidateKey{kind: Kind(row.Provider), id: row.ProviderSubtitleID}] = true
	}
	return blocked, nil
}

type releaseEvidence struct {
	group, service     string
	source, resolution int
}

// Field weights rank a single matching field above every combination of the fields after it.
const (
	groupWeight      = 8
	serviceWeight    = 4
	sourceWeight     = 2
	resolutionWeight = 1
)

func releaseFields(kind MediaKind, name string) releaseEvidence {
	if name == "" {
		return releaseEvidence{}
	}
	evidence := releaseEvidence{service: streamingService(name)}
	if kind == Movie {
		if info, ok := parser.ParseMovie(name); ok {
			evidence.group, evidence.source, evidence.resolution = info.ReleaseGroup, info.Quality.Source, info.Quality.Resolution
		}
	} else if info, ok := parser.ParseEpisode(name); ok {
		evidence.group, evidence.source, evidence.resolution = info.ReleaseGroup, info.Quality.Source, info.Quality.Resolution
	}
	return evidence
}

// rate returns the candidate's release score and whether its hash claim survives. A hash
// claim is dropped only when both release names declare different sources.
func (scene releaseEvidence) rate(media MediaKind, candidate Candidate) (int, bool) {
	if scene == (releaseEvidence{}) {
		return 0, candidate.HashMatch
	}
	if candidate.Kind != Gestdown {
		other := releaseFields(media, candidate.ReleaseName)
		contradicted := scene.source != 0 && other.source != 0 && scene.source != other.source
		return scene.score(other), candidate.HashMatch && !contradicted
	}
	// Subvault versions are bare fragments such as "AMZN-NTb", each naming a separate release.
	best := 0
	for version := range strings.SplitSeq(candidate.ReleaseName, ",") {
		version = strings.TrimSpace(version)
		quality := parser.ParseEpisodeQuality(version)
		other := releaseEvidence{service: streamingService(version), source: quality.Source, resolution: quality.Resolution}
		if scene.group != "" && versionMatchesGroup(version, scene.group) {
			other.group = scene.group
		}
		best = max(best, scene.score(other))
	}
	return best, candidate.HashMatch
}

func (scene releaseEvidence) score(other releaseEvidence) int {
	var score int
	if scene.group != "" && strings.EqualFold(scene.group, other.group) {
		score += groupWeight
	}
	if scene.service != "" && scene.service == other.service {
		score += serviceWeight
	}
	if scene.source != 0 && scene.source == other.source {
		score += sourceWeight
	}
	if scene.resolution != 0 && scene.resolution == other.resolution {
		score += resolutionWeight
	}
	return score
}

// Case-sensitive, so title words such as "Max" or "Stan" do not count.
var streamingServices = map[string]string{
	"AMZN": "AMZN", "ATVP": "ATVP", "CRAV": "CRAV", "DSNP": "DSNP", "HMAX": "HMAX", "MAX": "HMAX",
	"HULU": "HULU", "NF": "NF", "PCOK": "PCOK", "PMTP": "PMTP", "ROKU": "ROKU", "STAN": "STAN",
}

func streamingService(name string) string {
	for _, token := range strings.FieldsFunc(name, func(char rune) bool {
		return !unicode.IsLetter(char) && !unicode.IsDigit(char)
	}) {
		if service, ok := streamingServices[token]; ok {
			return service
		}
	}
	return ""
}

func versionMatchesGroup(version, group string) bool {
	if strings.EqualFold(version, group) {
		return true
	}
	for idx, char := range version {
		if (char == ' ' || char == '.' || char == '_' || char == '-') && strings.EqualFold(version[idx+1:], group) {
			return true
		}
	}
	return false
}
