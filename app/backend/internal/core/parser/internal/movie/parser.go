// Package movie ports Radarr's movie parser at 33b361f3b2dffe73535387a6798c43c20e48147e.
package movie

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/dlclark/regexp2/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

// Info is the metadata Radarr infers from a movie release or file name.
type Info struct {
	Titles             []string
	Year               int
	Edition            string
	Quality            QualityModel
	ReleaseGroup       string
	Languages          []int
	ImdbID             string
	TmdbID             int
	HardcodedSubs      string
	ReleaseHash        string
	OriginalTitle      string
	ReleaseTitle       string
	SimpleReleaseTitle string
}

// Parse parses a movie release or file name; ok is false if no movie was found.
func Parse(s *rx.Session, title string) (info Info, ok bool) {
	return parseMovieTitle(s, title, false)
}

func parseMovieTitle(s *rx.Session, title string, isDir bool) (Info, bool) {
	if !validateTitle(s, title) {
		return Info{}, false
	}

	originalTitle := title
	if s.IsMatch(reversedTitleRegex, title) {
		stem := removeFileExtension(s, title)
		reversed := utf16.Encode([]rune(stem))
		slices.Reverse(reversed)
		title = string(utf16.Decode(reversed)) + title[len(stem):]
	}

	releaseTitle := removeFileExtension(s, title)
	releaseTitle = strings.Trim(releaseTitle, "-_")
	releaseTitle = strings.ReplaceAll(releaseTitle, "【", "[")
	releaseTitle = strings.ReplaceAll(releaseTitle, "】", "]")

	simpleTitle := simpleTitleRegex.Replace(s, releaseTitle)
	simpleTitle = websitePrefixRegex.Replace(s, simpleTitle)
	simpleTitle = websitePostfixRegex.Replace(s, simpleTitle)
	simpleTitle = cleanTorrentSuffixRegex.Replace(s, simpleTitle)
	invalidRevision := false
	simpleTitle = s.ReplaceFunc(cleanQualityBracketsRegex, simpleTitle, func(m regexp2.Match) string {
		q := parseQualityName(s, m.String())
		invalidRevision = invalidRevision || q.invalidRevision
		if q.Quality.ID != qualityUnknown.ID {
			return ""
		}
		return m.String()
	})
	if invalidRevision {
		return Info{}, false
	}

	m := matchMovie(s, simpleTitle, reportMovieTitleRegex)
	if m == nil && isDir {
		m = matchMovie(s, simpleTitle, reportMovieTitleFolderRegex)
	}
	if m == nil {
		return Info{}, false
	}

	titleGroup := m.GroupByName("title")
	result := Info{
		Titles:  movieTitles(s, titleGroup.String()),
		Edition: strings.ReplaceAll(rx.Group(m, "edition"), ".", " "),
	}
	result.Year, _ = parseInt(rx.Group(m, "year"))

	simpleReleaseTitle := simplifyReleaseTitle(s, releaseTitle)
	// Radarr uses the capture's offset in simpleTitle, even when simplification changed it.
	if strings.TrimSpace(titleGroup.String()) != "" {
		runes := []rune(simpleReleaseTitle)
		end := titleGroup.RuneIndex + titleGroup.RuneLength
		if end > len(runes) {
			return Info{}, false
		}
		replacement := "A Movie"
		if strings.Contains(titleGroup.String(), ".") {
			replacement = "A.Movie"
		}
		simpleReleaseTitle = string(runes[:titleGroup.RuneIndex]) + replacement + string(runes[end:])
	}

	result.ReleaseGroup = parseReleaseGroup(s, simpleReleaseTitle)
	if group := rx.Group(m, "subgroup"); strings.TrimSpace(group) != "" {
		result.ReleaseGroup = group
	}

	result.HardcodedSubs = parseHardcodedSubs(s, title)
	languageTitle := simpleReleaseTitle
	if strings.TrimSpace(result.ReleaseGroup) != "" {
		languageTitle = strings.ReplaceAll(languageTitle, result.ReleaseGroup, "RlsGrp")
	}
	result.Languages = parseLanguages(s, languageTitle)
	result.Quality = parseQuality(s, title)
	if result.Quality.invalidRevision {
		return Info{}, false
	}

	if strings.TrimSpace(result.Edition) == "" {
		result.Edition = parseEdition(s, simpleReleaseTitle)
	}
	hash := strings.Trim(rx.Group(m, "hash"), "[]")
	if hash != "1280x720" {
		result.ReleaseHash = hash
	}

	result.OriginalTitle = originalTitle
	result.ReleaseTitle = releaseTitle
	result.SimpleReleaseTitle = simpleReleaseTitle
	if match := s.Match(reportImdbID, simpleReleaseTitle); match != nil {
		result.ImdbID = rx.Group(match, "imdbid")
	}
	if match := s.Match(reportTmdbID, simpleReleaseTitle); match != nil {
		result.TmdbID, _ = parseInt(rx.Group(match, "tmdbid"))
	}
	return result, true
}

func matchMovie(s *rx.Session, title string, patterns []*regexp2.Regexp) *regexp2.Match {
	for _, re := range patterns {
		m := s.Match(re, title)
		if hasGroup(m, "title") && rx.Group(m, "title") != "(" {
			return m
		}
	}
	return nil
}

func validateTitle(s *rx.Session, title string) bool {
	lower := strings.ToLower(title)
	if strings.Contains(lower, "password") && strings.Contains(lower, "yenc") {
		return false
	}
	if !strings.ContainsFunc(title, func(r rune) bool {
		return r <= 0xFFFF && (unicode.IsLetter(r) || unicode.IsDigit(r))
	}) {
		return false
	}
	stem := removeFileExtension(s, title)
	for _, re := range rejectHashedReleasesRegex {
		if s.IsMatch(re, stem) {
			return false
		}
	}
	return true
}

func movieTitles(s *rx.Session, title string) []string {
	name := strings.ReplaceAll(title, "_", " ")
	name = s.Replace(normalizeAlternativeTitleRegex, name, " AKA ")
	name = strings.Trim(s.Replace(requestInfoRegex, name, ""), " ")

	var joined strings.Builder
	parts := strings.Split(name, ".")
	previousAcronym := false
	for i, part := range parts {
		next := ""
		if i+1 < len(parts) {
			next = parts[i+1]
		}
		_, partIsInt := parseInt(part)
		_, nextIsInt := parseInt(next)
		lower := strings.ToLower(part)
		if (singleChar(part) && lower != "a" && !partIsInt &&
			(previousAcronym || i < len(parts)-1) && (previousAcronym || !singleChar(next) || !nextIsInt)) ||
			(lower == "a" && (previousAcronym || singleChar(next))) || lower == "dr" {
			joined.WriteString(part)
			joined.WriteByte('.')
			previousAcronym = true
		} else {
			if previousAcronym {
				joined.WriteByte(' ')
				previousAcronym = false
			}
			joined.WriteString(part)
			joined.WriteByte(' ')
		}
	}

	name = strings.Trim(joined.String(), " ")
	titles := []string{name}
	unbracketed := s.Replace(bracketedAlternativeTitleRegex, name, "$1 AKA $2")
	matches := s.Matches(alternativeTitleRegex, unbracketed)
	runes := []rune(unbracketed)
	pos := 0
	for _, m := range matches {
		part := string(runes[pos:m.RuneIndex])
		if strings.TrimSpace(part) != "" && part != name {
			titles = append(titles, part)
		}
		pos = m.RuneIndex + m.RuneLength
	}
	part := string(runes[pos:])
	if strings.TrimSpace(part) != "" && part != name {
		titles = append(titles, part)
	}
	return titles
}

func singleChar(input string) bool {
	for _, r := range input {
		return r <= 0xFFFF && len(input) == len(string(r))
	}
	return false
}

func parseEdition(s *rx.Session, title string) string {
	if m := s.Match(reportEditionRegex, title); m != nil {
		if edition := rx.Group(m, "edition"); strings.TrimSpace(edition) != "" {
			return strings.ReplaceAll(edition, ".", " ")
		}
	}
	return ""
}

func parseHardcodedSubs(s *rx.Session, title string) string {
	m := lastMatch(s.Matches(hardcodedSubsRegex, title))
	switch {
	case hasGroup(m, "hcsub"):
		return rx.Group(m, "hcsub")
	case hasGroup(m, "hc"):
		return "Generic Hardcoded Subs"
	default:
		return ""
	}
}

func hasGroup(m *regexp2.Match, group string) bool {
	return m != nil && rx.Success(m, group)
}

func lastMatch(matches []*regexp2.Match) *regexp2.Match {
	if len(matches) == 0 {
		return nil
	}
	return matches[len(matches)-1]
}
