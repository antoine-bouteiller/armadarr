package movie

import (
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

var germanUmlauts = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "Ä", "Ae", "Ö", "Oe", "Ü", "Ue", "ß", "ss")

// CleanTitle normalizes a title for Radarr's cleaned-title lookups.
func CleanTitle(title string) string {
	if strings.TrimSpace(title) == "" {
		return title
	}
	if _, ok := parseInteger(title, 64); ok {
		return title
	}

	title = rx.NewSession().Replace(normalizeRegex, title, "")
	return removeAccent(germanUmlauts.Replace(lowerInvariant(title)))
}

func normalizeTitle(s *rx.Session, title string) string {
	title = s.Replace(punctuationRegex, title, "")
	title = s.Replace(articleWordRegex, title, "")
	title = s.Replace(duplicateSpacesRegex, title, " ")
	title = s.Replace(specialCharRegex, title, "")
	return strings.ToLower(strings.TrimSpace(title))
}

func simplifyReleaseTitle(s *rx.Session, title string) string {
	return s.Replace(simpleReleaseTitleRegex, title, "")
}

func removeAccent(title string) string {
	return norm.NFC.String(strings.Map(func(r rune) rune {
		if r <= 0xFFFF && unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFD.String(title)))
}

func lowerInvariant(value string) string {
	return strings.Map(func(r rune) rune {
		if r == 'İ' {
			return r
		}
		return unicode.ToLower(r)
	}, value)
}

func parseInt(s string) (int, bool) {
	n, ok := parseInteger(s, 32)
	return int(n), ok
}

func parseInteger(s string, bits int) (int64, bool) {
	s = strings.TrimRight(s, "\x00")
	s = strings.Trim(s, " \t\r\n\v\f")
	n, err := strconv.ParseInt(s, 10, bits)
	if err != nil {
		return 0, false
	}
	return n, true
}
