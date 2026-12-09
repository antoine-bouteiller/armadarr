package evaluation

import (
	"slices"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
)

func TestChoosePrefersOnlyEligiblePacksAndClaimsExactCoverage(t *testing.T) {
	single := Verdict{QualityAllowed: true, Score: Score{Known: true, Value: 100}}
	pack := Verdict{QualityAllowed: true, Score: Score{Known: true, Value: 20}}
	candidates := []Candidate{
		{Kind: parser.MediaSeries, Coverage: []int32{1}, Wanted: 1, Verdict: single},
		{Kind: parser.MediaSeries, Coverage: []int32{2}, Wanted: 1, Verdict: single},
		{Kind: parser.MediaSeries, Coverage: []int32{1, 3}, Wanted: 1, FullPack: true, Verdict: pack},
		{Kind: parser.MediaSeries, Coverage: []int32{1, 3}, Wanted: 1, FullPack: true, Verdict: pack, ListingOrder: 1},
		{Kind: parser.MediaSeries, Coverage: []int32{4}, Wanted: 0, Verdict: single},
	}
	if got := Choose(candidates); !slices.Equal(got, []int{2, 1}) {
		t.Fatalf("winners = %v, want the pack once and only the uncovered single", got)
	}
	for i := 2; i <= 3; i++ {
		candidates[i].Reasons = []Reason{{Code: ReasonUnaired, EpisodeID: 3}}
	}
	if got := Choose(candidates); !slices.Equal(got, []int{0, 1}) {
		t.Fatalf("winners = %v, want both singles when packs are rejected", got)
	}
}

func TestChooseBreaksTiesInContractOrder(t *testing.T) {
	for _, tc := range []struct {
		name   string
		prefer func(*Candidate, *Candidate)
	}{
		{"rank beats score", func(a, b *Candidate) { a.Rank++; b.Score.Value++ }},
		{"score beats wanted count", func(a, b *Candidate) { a.Score.Value++; b.Wanted++ }},
		{"wanted count beats preferred size", func(a, b *Candidate) { a.Wanted++; b.PreferredDistance = ptr(0.0) }},
		{"known preferred distance beats unknown", func(a, b *Candidate) { a.PreferredDistance = ptr(12.0); b.SourcePriority-- }},
		{"closer preferred size beats priority", func(a, b *Candidate) {
			a.PreferredDistance, b.PreferredDistance = ptr(3.0), ptr(4.0)
			b.SourcePriority--
		}},
		{"better priority beats indexer ID", func(a, b *Candidate) { a.SourcePriority--; b.IndexerID-- }},
		{"indexer ID beats name", func(a, b *Candidate) { a.IndexerID--; b.ReleaseName = "a" }},
		{"ascending release name beats listing order", func(a, b *Candidate) { a.ReleaseName = "a"; b.ListingOrder-- }},
		{"listing order beats slice order", func(a, _ *Candidate) { a.ListingOrder-- }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			best := Candidate{
				Verdict: Verdict{QualityAllowed: true, Rank: 2, Score: Score{Value: 10, Known: true}},
				Kind:    parser.MediaMovie, Coverage: []int32{7}, Wanted: 1, SourcePriority: 10, IndexerID: 3, ReleaseName: "b", ListingOrder: 1,
			}
			other := best
			tc.prefer(&best, &other)
			if got := Choose([]Candidate{other, best}); !slices.Equal(got, []int{1}) {
				t.Fatalf("winners = %v, want [1]", got)
			}
		})
	}
}

func TestChooseDoesNotConfuseMovieAndEpisodeIDs(t *testing.T) {
	movie := Candidate{Verdict: Verdict{QualityAllowed: true, Score: Score{Known: true}}, Kind: parser.MediaMovie, Coverage: []int32{7}, Wanted: 1}
	episode := movie
	episode.Kind = parser.MediaSeries
	episode.ListingOrder = 1
	if got := Choose([]Candidate{movie, episode}); !slices.Equal(got, []int{0, 1}) {
		t.Fatalf("winners = %v, want both candidates", got)
	}
}
