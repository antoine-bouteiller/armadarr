// Package subtitles manages library sidecar subtitle files.
package subtitles

import (
	"regexp"
	"strings"
	"sync"
	"unicode"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
)

var (
	formattingTag = lazyPattern(`(?i)<(?:/?[ibu]|/font|font(?:[ \t]+[^<>]*)?)>`)
	emptyTagPair  = lazyPattern(`(?i)<i>([\s\p{Z}]*)</i>|<b>([\s\p{Z}]*)</b>|<u>([\s\p{Z}]*)</u>|<font(?:[ \t]+[^<>]*)?>([\s\p{Z}]*)</font>`)
	speakerLabel  = lazyPattern(`^[\p{Lu}\p{Nd} '.-]+: `)
)

func lazyPattern(pattern string) func() *regexp.Regexp {
	return sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(pattern) })
}

// StripHearingImpaired removes annotations from a full SubRip subtitle.
// It returns unparseable input unchanged. Callers must not pass forced subtitles.
func StripHearingImpaired(srt []byte) []byte {
	cues, err := transcoding.ParseSRT(srt)
	if err != nil {
		return srt
	}
	changed := false
	kept := cues[:0]
	for _, cue := range cues {
		text := stripSDHText(cue.Text)
		if text == "" {
			changed = true
			continue
		}
		number := len(kept) + 1
		changed = changed || cue.Number != number || cue.Text != text
		cue.Number, cue.Text = number, text
		kept = append(kept, cue)
	}
	if !changed {
		return srt
	}
	return transcoding.FormatSRT(kept)
}

func stripSDHText(text string) string {
	lines := strings.Split(text, "\n")
	dialogue, last := 0, 0
	for index, line := range lines {
		lines[index] = stripSDHLine(line)
		if strings.TrimSpace(formattingTag().ReplaceAllString(lines[index], "")) != "" {
			dialogue++
			last = index
		}
	}
	if dialogue == 0 {
		return ""
	}
	if dialogue == 1 && len(lines) > 1 {
		line := lines[last]
		plain := visibleLine(line)
		left := strings.TrimLeftFunc(plain.text, unicode.IsSpace)
		if strings.HasPrefix(left, "-") {
			spoken := strings.TrimLeftFunc(left[1:], unicode.IsSpace)
			if spoken == "" {
				return ""
			}
			lines[last] = plain.remove(line, textSpan{0, len(plain.text) - len(spoken)})
		}
	}
	text = strings.Join(lines, "\n")
	// Remove empty innermost pairs first. Keep their whitespace, which may include
	// a line break between two lines of dialogue.
	for {
		cleaned := emptyTagPair().ReplaceAllString(text, "${1}${2}${3}${4}")
		if cleaned == text {
			break
		}
		text = cleaned
	}
	var result strings.Builder
	wroteDialogue := false
	for line := range strings.SplitSeq(text, "\n") {
		if strings.TrimSpace(formattingTag().ReplaceAllString(line, "")) == "" {
			// Retain tags that style text on another line, but drop the empty line.
			result.WriteString(strings.Join(formattingTag().FindAllString(line, -1), ""))
			continue
		}
		if wroteDialogue {
			result.WriteByte('\n')
		}
		result.WriteString(line)
		wroteDialogue = true
	}
	return result.String()
}

func stripSDHLine(line string) string {
	plain := visibleLine(line)
	brackets := enclosed(plain.text, '[', ']')
	if len(brackets) > 0 {
		line = plain.remove(line, brackets...)
		plain = visibleLine(line)
	}
	left := strings.TrimLeftFunc(plain.text, unicode.IsSpace)
	trimmed := strings.TrimRightFunc(left, unicode.IsSpace)
	withoutDash := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
	parens := enclosed(withoutDash, '(', ')')
	if (len(parens) == 1 && parens[0] == (textSpan{0, len(withoutDash)})) ||
		strings.IndexFunc(trimmed, func(char rune) bool {
			return char != '♪' && char != '♫' && char != '#' && !unicode.IsSpace(char)
		}) == -1 || (len(brackets) > 0 && withoutDash == "") {
		return plain.remove(line, textSpan{0, len(plain.text)})
	}
	label := speakerLabel().FindString(left)
	capitals := 0
	for _, char := range label {
		if unicode.IsUpper(char) {
			capitals++
		}
	}
	start := len(plain.text) - len(left)
	labelStart := start
	if capitals >= 2 {
		spoken := strings.TrimLeftFunc(left[len(label):], unicode.IsSpace)
		if spoken != "" && strings.HasPrefix(left, "- ") {
			labelStart += len("- ")
		}
		left = spoken
		trimmed = strings.TrimRightFunc(left, unicode.IsSpace)
	}
	if len(brackets) > 0 || capitals >= 2 {
		end := len(plain.text) - len(left)
		line = plain.remove(line, textSpan{0, start}, textSpan{labelStart, end}, textSpan{end + len(trimmed), len(plain.text)})
	}
	return line
}

type textSpan struct{ start, end int }

func enclosed(text string, opening, closing byte) []textSpan {
	var spans []textSpan
	depth, start := 0, 0
	for index := 0; index < len(text); index++ {
		switch {
		case text[index] == opening:
			if depth == 0 {
				start = index
			}
			depth++
		case text[index] == closing && depth > 0:
			depth--
			if depth == 0 {
				spans = append(spans, textSpan{start, index + 1})
			}
		}
	}
	return spans
}

// Map visible bytes back to their raw positions so matches can span formatting tags.
type visible struct {
	text      string
	positions []int
}

func visibleLine(raw string) visible {
	tags := formattingTag().FindAllStringIndex(raw, -1)
	if len(tags) == 0 {
		return visible{text: raw}
	}
	var plain strings.Builder
	positions := make([]int, 0, len(raw))
	for index := 0; index < len(raw); index++ {
		if len(tags) > 0 && index == tags[0][0] {
			index = tags[0][1] - 1
			tags = tags[1:]
			continue
		}
		plain.WriteByte(raw[index])
		positions = append(positions, index)
	}
	return visible{text: plain.String(), positions: positions}
}

func (plain visible) remove(raw string, spans ...textSpan) string {
	var result strings.Builder
	kept := 0
	for _, span := range spans {
		if plain.positions == nil {
			result.WriteString(raw[kept:span.start])
			kept = span.end
			continue
		}
		for _, index := range plain.positions[span.start:span.end] {
			result.WriteString(raw[kept:index])
			kept = index + 1
		}
	}
	result.WriteString(raw[kept:])
	return result.String()
}
