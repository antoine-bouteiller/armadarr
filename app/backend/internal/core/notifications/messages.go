package notifications

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/notifications/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func issueMessage(issue tasks.StoredIssue, now time.Time) string {
	var message strings.Builder
	if issue.NotifiedAt == nil {
		message.WriteString("⚠️ ")
	} else {
		days := now.Sub(issue.FirstSeenAt) / (24 * time.Hour)
		fmt.Fprintf(&message, "⏰ Still open after %d days · ", days)
	}
	fmt.Fprintf(&message, "%s · %s\n%s", issue.Source, issue.Reason, issue.Subject)
	for _, name := range slices.Sorted(maps.Keys(issue.Params)) {
		fmt.Fprintf(&message, "\n%s: %s", name, issue.Params[name])
	}
	return truncateMessage(message.String())
}

func (group historyGroup) message() string {
	var text strings.Builder
	grabbed := group.event == sqlc.HistoryEventGrabbed
	if grabbed {
		text.WriteString("⬇️ Grabbed ")
	} else {
		text.WriteString("✅ Imported ")
	}
	text.WriteString(group.title)
	if group.year != 0 {
		fmt.Fprintf(&text, " (%d)", group.year)
	}
	if len(group.episodes) > 0 {
		text.WriteByte(' ')
		text.WriteString(episodeRanges(group.episodes))
	}
	text.WriteByte('\n')
	text.WriteString(group.sourceTitle)
	if grabbed {
		d := group.data
		fmt.Fprintf(&text, "\n%s · %s → %s · %s", d.Quality, d.IndexerName, d.ClientName, d.Origin)
	}
	return truncateMessage(text.String())
}

func episodeRanges(episodes []historyEpisode) string {
	sorted := slices.Clone(episodes)
	slices.SortFunc(sorted, func(a, b historyEpisode) int {
		return cmp.Or(cmp.Compare(a.season, b.season), cmp.Compare(a.number, b.number))
	})
	sorted = slices.Compact(sorted)
	var ranges []string
	for len(sorted) > 0 {
		first := sorted[0]
		end := 1
		for end < len(sorted) && sorted[end].season == first.season && sorted[end].number == sorted[end-1].number+1 {
			end++
		}
		label := fmt.Sprintf("S%02dE%02d", first.season, first.number)
		if end > 1 {
			label += fmt.Sprintf("–E%02d", sorted[end-1].number)
		}
		ranges = append(ranges, label)
		sorted = sorted[end:]
	}
	return strings.Join(ranges, ", ")
}

func truncateMessage(text string) string {
	const limit = 4096
	var units, cut int
	for i, r := range text {
		if units < limit {
			cut = i // This prefix still has room for an ellipsis.
		}
		units += utf16.RuneLen(r)
		if units > limit {
			return text[:cut] + "…"
		}
	}
	return text
}
