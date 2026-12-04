package series

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/dlclark/regexp2/v2"
	"golang.org/x/text/unicode/norm"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

var (
	fileExtensionRegex = rx.MustCompile(`\.[a-z0-9]{2,4}$`, regexp2.IgnoreCase)
	numbers            = [...]string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}
)

func removeFileExtension(s *rx.Session, title string) string {
	return s.ReplaceFunc(fileExtensionRegex, title, func(m regexp2.Match) string {
		ext := lowerInvariant(m.String())
		if _, found := mediaExtensions[ext]; found || ext == ".par2" || ext == ".nzb" {
			return ""
		}
		return m.String()
	})
}

func reverseTitle(s *rx.Session, title string) string {
	if !s.IsMatch(reversedTitleRegex, title) {
		return title
	}
	base := removeFileExtension(s, title)
	runes := []rune(base)
	for i, j := 0, len(runes)-1; i < j; i, j = i+1, j-1 {
		runes[i], runes[j] = runes[j], runes[i]
	}
	return string(runes) + title[len(base):]
}

func stripTitleWrappers(s *rx.Session, title string) string {
	title = websitePrefixRegex.Replace(s, title)
	title = websitePostfixRegex.Replace(s, title)
	return cleanTorrentSuffixRegex.Replace(s, title)
}

func simplifyTitle(s *rx.Session, title string) string {
	if !validateTitle(s, title) {
		return title
	}
	return stripTitleWrappers(s, reverseTitle(s, title))
}

func parseSeriesName(s *rx.Session, title string) string {
	if i, ok := ParseTitle(s, title); ok {
		return i.SeriesTitle
	}
	return cleanTitle(s, title)
}

// CleanTitle normalizes a series title for comparison as in Sonarr's CleanSeriesTitle.
func CleanTitle(title string) string {
	return cleanTitle(rx.NewSession(), title)
}

func cleanTitle(session *rx.Session, title string) string {
	if strings.TrimSpace(title) == "" {
		return title
	}
	if _, err := strconv.ParseInt(integerInput(title), 10, 64); err == nil {
		return title
	}
	title = session.Replace(percentRegex, title, "percent")
	return removeDiacritics(lowerInvariant(normalizeRegex.Replace(session, title)))
}

func normalizeEpisodeTitle(session *rx.Session, title string) string {
	for _, re := range specialEpisodeTitleRegex {
		if m := session.Match(re, title); m != nil {
			title = rx.Group(m, "episodetitle")
			break
		}
	}
	title = session.Replace(partRegex, title, "")
	title = session.Replace(punctuationRegex, title, " ")
	title = session.Replace(duplicateSpacesRegex, title, " ")
	return lowerInvariant(strings.TrimSpace(title))
}

func normalizeTitle(s *rx.Session, title string) string {
	title = s.Replace(punctuationRegex, title, "")
	title = s.Replace(articleWordRegex, title, "")
	title = s.Replace(duplicateSpacesRegex, title, " ")
	return lowerInvariant(strings.TrimSpace(title))
}

func lowerInvariant(input string) string {
	return strings.Map(func(r rune) rune {
		if r == 'İ' {
			return r
		}
		return unicode.ToLower(r)
	}, input)
}

func parseInt(value string) (int, bool) {
	n, err := strconv.ParseInt(integerInput(value), 10, 32)
	if err != nil {
		return 0, false
	}
	return int(n), true
}

func integerInput(value string) string {
	return strings.Trim(strings.TrimRight(value, "\x00"), " \t\n\v\f\r")
}

func parseNumber(value string) (int, bool) {
	if n, ok := parseInt(convertToNumerals(value)); ok {
		return n, true
	}
	lower := lowerInvariant(value)
	for i, name := range numbers {
		if name == lower {
			return i, true
		}
	}
	return 0, false
}

func convertToNumerals(input string) string {
	return strings.Map(func(char rune) rune {
		if char >= '0' && char <= '9' || char > 0xffff {
			return char
		}
		for _, digit := range unicode.Nd.R16 {
			if char >= rune(digit.Lo) && char <= rune(digit.Hi) && (char-rune(digit.Lo))%rune(digit.Stride) == 0 {
				return '0' + ((char-rune(digit.Lo))/rune(digit.Stride))%10
			}
		}
		return char
	}, norm.NFKC.String(input))
}

func groupFound(m *regexp2.Match, name string) bool {
	return m != nil && rx.Success(m, name)
}

func groupEnd(m *regexp2.Match, name string) int {
	if g := m.GroupByName(name); g != nil && len(g.Captures) > 0 {
		return g.RuneIndex + g.RuneLength
	}
	return 0
}

func lastMatch(matches []*regexp2.Match) *regexp2.Match {
	if len(matches) == 0 {
		return nil
	}
	return matches[len(matches)-1]
}
