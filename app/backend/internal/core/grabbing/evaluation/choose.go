package evaluation

import (
	"cmp"
	"slices"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
)

// Candidate attaches automated-selection facts to a verdict for a valid, exactly matched offer.
type Candidate struct {
	Verdict
	Kind                      parser.MediaKind
	Coverage                  []int32 // movie or episode IDs, namespaced by Kind
	FullPack                  bool
	Wanted                    int // distinct wanted items covered
	SourcePriority, IndexerID int32
	ReleaseName               string
	ListingOrder              int // deterministic source enumeration, not arrival order
}

// Choose returns indices of the eligible disjoint winners, in submission order. It does not
// mutate the candidates.
func Choose(candidates []Candidate) []int {
	var order []int
	for i, c := range candidates {
		if c.Wanted > 0 && len(c.Coverage) > 0 && c.Eligible() {
			order = append(order, i)
		}
	}
	slices.SortStableFunc(order, func(i, j int) int { return compare(candidates[i], candidates[j]) })
	type target struct {
		kind parser.MediaKind
		id   int32
	}
	claimed := make(map[target]bool)
	var winners []int
	for _, i := range order {
		candidate := candidates[i]
		if slices.ContainsFunc(candidate.Coverage, func(id int32) bool { return claimed[target{candidate.Kind, id}] }) {
			continue
		}
		winners = append(winners, i)
		for _, id := range candidate.Coverage {
			claimed[target{candidate.Kind, id}] = true
		}
	}
	return winners
}

func compare(left, right Candidate) int {
	if left.FullPack != right.FullPack {
		if left.FullPack {
			return -1
		}
		return 1
	}
	return cmp.Or(
		cmp.Compare(right.Rank, left.Rank),
		cmp.Compare(right.Score.Value, left.Score.Value),
		cmp.Compare(right.Wanted, left.Wanted),
		compareDistance(left.PreferredDistance, right.PreferredDistance),
		cmp.Compare(left.SourcePriority, right.SourcePriority),
		cmp.Compare(left.IndexerID, right.IndexerID),
		cmp.Compare(left.ReleaseName, right.ReleaseName),
		cmp.Compare(left.ListingOrder, right.ListingOrder),
	)
}

// Put a known distance before an unknown one. Skipping the key for mixed pairs would let an
// unknown-size release and two known releases form a cycle in the sort order.
func compareDistance(left, right *float64) int {
	switch {
	case left == nil && right == nil:
		return 0
	case left == nil:
		return 1
	case right == nil:
		return -1
	default:
		return cmp.Compare(*left, *right)
	}
}
