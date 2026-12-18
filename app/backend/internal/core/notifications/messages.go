package notifications

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/notifications/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/frontend"
)

var englishCatalogue = sync.OnceValue(func() catalogue { return mustCatalogue(frontend.EnglishMessages()) })

// issueMessage names the issue's title when it concerns one, and its subject otherwise.
func issueMessage(issue tasks.StoredIssue, title string, now time.Time) string {
	var message strings.Builder
	if issue.NotifiedAt == nil {
		message.WriteString("⚠️ ")
	} else {
		days := now.Sub(issue.FirstSeenAt) / (24 * time.Hour)
		fmt.Fprintf(&message, "⏰ Still open after %d days · ", days)
	}
	// Keep in sync with the client's sourceLabel and issueMessage.
	source := strings.ReplaceAll(string(issue.Source), ".", "_")
	english := englishCatalogue()
	label, ok := english.text("issues_source_"+source, nil)
	if !ok {
		label = string(issue.Source)
	}
	inputs := maps.Clone(issue.Params)
	if inputs == nil {
		inputs = map[string]string{}
	}
	inputs["subject"] = issue.Subject
	text, ok := english.text("issue_"+source+"_"+string(issue.Reason), inputs)
	if !ok {
		text, _ = english.text("issue_unknown", nil)
	}
	if title == "" {
		title = issue.Subject
	}
	fmt.Fprintf(&message, "%s · %s\n%s", label, text, title)
	return truncateMessage(message.String())
}

// catalogue holds the issue texts of an inlang message file.
type catalogue map[string]catalogueMessage

type catalogueMessage struct {
	selector string
	variants map[string]string // keyed by the selector's value, "*" matches any other
}

var placeholder = regexp.MustCompile(`\{(\w+)\}`)

func mustCatalogue(raw []byte) catalogue {
	parsed, err := parseCatalogue(raw)
	if err != nil {
		panic(err)
	}
	return parsed
}

// parseCatalogue reads the issue texts: plain strings and messages with one selector.
func parseCatalogue(raw []byte) (catalogue, error) {
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("parse messages: %w", err)
	}
	parsed := catalogue{}
	for key, value := range entries {
		if !strings.HasPrefix(key, "issue_") && !strings.HasPrefix(key, "issues_source_") {
			continue
		}
		var text string
		if json.Unmarshal(value, &text) == nil {
			parsed[key] = catalogueMessage{variants: map[string]string{"*": text}}
			continue
		}
		var forms []struct {
			Selectors []string          `json:"selectors"`
			Match     map[string]string `json:"match"`
		}
		if err := json.Unmarshal(value, &forms); err != nil || len(forms) != 1 || len(forms[0].Selectors) != 1 {
			return nil, fmt.Errorf("message %s: unsupported format", key)
		}
		selector := forms[0].Selectors[0]
		variants := map[string]string{}
		for match, text := range forms[0].Match {
			value, ok := strings.CutPrefix(match, selector+"=")
			if !ok {
				return nil, fmt.Errorf("message %s: variant %q does not match on %s", key, match, selector)
			}
			variants[value] = text
		}
		if _, ok := variants["*"]; !ok {
			return nil, fmt.Errorf("message %s: no fallback variant", key)
		}
		parsed[key] = catalogueMessage{selector, variants}
	}
	return parsed, nil
}

func (c catalogue) text(key string, inputs map[string]string) (string, bool) {
	message, ok := c[key]
	if !ok {
		return "", false
	}
	text, ok := message.variants[inputs[message.selector]]
	if !ok {
		text = message.variants["*"]
	}
	return placeholder.ReplaceAllStringFunc(text, func(name string) string {
		return inputs[name[1:len(name)-1]]
	}), true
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
