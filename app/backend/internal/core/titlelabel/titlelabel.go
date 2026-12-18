// Package titlelabel names the movie or series, and the episodes, that an issue or event concerns.
package titlelabel

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/titlelabel/internal/sqlc"
)

// Episode is a season and episode number.
type Episode struct{ Season, Number int32 }

// Format renders `Title (Year) S01E01–E02, S02E01`, without the year when it is 0.
func Format(title string, year int32, episodes []Episode) string {
	var text strings.Builder
	text.WriteString(title)
	if year != 0 {
		fmt.Fprintf(&text, " (%d)", year)
	}
	if ranges := episodeRanges(episodes); ranges != "" {
		text.WriteByte(' ')
		text.WriteString(ranges)
	}
	return text.String()
}

func episodeRanges(episodes []Episode) string {
	sorted := slices.Clone(episodes)
	slices.SortFunc(sorted, func(a, b Episode) int {
		return cmp.Or(cmp.Compare(a.Season, b.Season), cmp.Compare(a.Number, b.Number))
	})
	sorted = slices.Compact(sorted)
	var ranges []string
	for len(sorted) > 0 {
		first := sorted[0]
		end := 1
		for end < len(sorted) && sorted[end].Season == first.Season && sorted[end].Number == sorted[end-1].Number+1 {
			end++
		}
		label := fmt.Sprintf("S%02dE%02d", first.Season, first.Number)
		if end > 1 {
			label += fmt.Sprintf("–E%02d", sorted[end-1].Number)
		}
		ranges = append(ranges, label)
		sorted = sorted[end:]
	}
	return strings.Join(ranges, ", ")
}

// Resolver reads the titles that issues concern.
type Resolver struct{ queries *sqlc.Queries }

// NewResolver returns a resolver over pool.
func NewResolver(pool *pgxpool.Pool) Resolver { return Resolver{sqlc.New(pool)} }

// Issues returns the label of the title each issue concerns, keyed by issue id. An issue that
// concerns no catalogued title has no entry.
func (r Resolver) Issues(ctx context.Context, ids []int32) (map[int32]string, error) {
	labels := make(map[int32]string)
	if len(ids) == 0 {
		return labels, nil
	}
	rows, err := r.queries.IssueTitles(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read issue titles: %w", err)
	}
	for _, row := range rows {
		episodes := make([]Episode, len(row.Seasons))
		for i := range row.Seasons {
			episodes[i] = Episode{row.Seasons[i], row.Numbers[i]}
		}
		labels[row.ID] = Format(row.Title, row.Year, episodes)
	}
	return labels, nil
}
