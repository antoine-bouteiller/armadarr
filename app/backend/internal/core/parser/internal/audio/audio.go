// Package audio separates subtitle tags from the audio evidence in release names.
package audio

import (
	"regexp"
	"slices"
	"strings"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

var (
	releaseWord        = regexp.MustCompile(`[\pL\pN\pM]+`)
	subtitleQualifiers = []string{"subtitles", "subtitle", "subs", "sub"}
)

// WithoutSubtitles masks qualified tokens, not language IDs: a separate audio
// occurrence of the same language survives. It also reports unmasked MULTi tags.
func WithoutSubtitles(session *rx.Session, title string, parseLanguages func(*rx.Session, string) []int) (tokens string, multi bool) {
	lowerTitle := strings.ToLower(title)
	if !strings.Contains(lowerTitle, "sub") && !strings.Contains(lowerTitle, "multi") {
		return title, false
	}
	words := releaseWord.FindAllStringIndex(title, -1)
	isLanguage := func(word string) bool {
		if strings.EqualFold(word, "multi") {
			return true
		}
		return slices.ContainsFunc(parseLanguages(session, " "+word+" "), func(id int) bool { return id != 0 })
	}
	var masked []byte
	mask := func(start, end int) {
		if masked == nil {
			masked = []byte(title)
		}
		for i := start; i < end; i++ {
			masked[i] = ' '
		}
	}
	for i, span := range words {
		word := title[span[0]:span[1]]
		lower := strings.ToLower(word)
		suffix, hasMulti := strings.CutPrefix(lower, "multi")
		compactMulti := hasMulti && slices.Contains(subtitleQualifiers, suffix)
		if !compactMulti && !slices.Contains(subtitleQualifiers, lower) {
			if compactSubtitle(word, lower, isLanguage) {
				mask(span[0], span[1])
			}
			continue
		}
		mask(span[0], span[1])

		before, after := 0, 0
		if i > 0 && !compactMulti {
			prev := words[i-1]
			gap := strings.TrimSpace(title[prev[1]:span[0]])
			before = qualifierLink(strings.TrimLeft(gap, "])}"))
			if before != 0 && !isLanguage(title[prev[0]:prev[1]]) {
				before = 0
			}
		}
		if i+1 < len(words) {
			next := words[i+1]
			gap := strings.TrimSpace(title[span[1]:next[0]])
			after = qualifierLink(strings.TrimRight(gap, "[({"))
			if after != 0 && !isLanguage(title[next[0]:next[1]]) {
				after = 0
			}
		}
		if before == 0 && after == 0 || compactMulti && after != explicitLink {
			continue
		}
		// A tighter separator binds the language list, but a linked MULTi
		// still belongs to the subtitle tag when that list follows it.
		multiBefore := before != 0 && strings.EqualFold(title[words[i-1][0]:words[i-1][1]], "multi")
		step := -1
		if after > before || (after == before && !multiBefore) {
			step = 1
			if multiBefore {
				prev := words[i-1]
				mask(prev[0], prev[1])
			}
		}
		for index := i + step; index >= 0 && index < len(words); index += step {
			start, end := words[index][0], words[index][1]
			mask(start, end)
			// A bare dot, space, underscore or dash may separate independent
			// tags. Only extend to explicitly joined languages, e.g. ENG/FRE.
			next := index + step
			if next < 0 || next >= len(words) {
				break
			}
			left, right := words[min(index, next)], words[max(index, next)]
			switch strings.TrimSpace(title[left[1]:right[0]]) {
			case "+", "/", ",", "&":
				if isLanguage(title[words[next][0]:words[next][1]]) {
					continue
				}
			}
			break
		}
	}
	for _, span := range words {
		if (masked == nil || masked[span[0]] != ' ') && strings.EqualFold(title[span[0]:span[1]], "multi") {
			multi = true
			break
		}
	}
	if masked != nil {
		// Underscores are release separators, but still word characters in
		// the upstream patterns (which use word boundaries for some tags).
		return strings.ReplaceAll(string(masked), "_", " "), multi
	}
	return title, multi
}

func compactSubtitle(word, lower string, isLanguage func(string) bool) bool {
	for _, qualifier := range subtitleQualifiers {
		if strings.HasPrefix(lower, qualifier) && isLanguage(word[len(qualifier):]) ||
			strings.HasSuffix(lower, qualifier) && isLanguage(word[:len(word)-len(qualifier)]) {
			return true
		}
	}
	return false
}

const explicitLink = 3

func qualifierLink(separator string) int {
	switch strings.TrimSpace(separator) {
	case ":", "=":
		return explicitLink
	case "-", "_":
		return 2
	case "", ".":
		return 1
	default: // Brackets and other punctuation separate tag groups.
		return 0
	}
}
