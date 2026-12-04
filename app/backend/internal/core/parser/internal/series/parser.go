// Package series ports the Sonarr episode parser at 03f822c78293981e6e1459fbce59d11476b2107f.
package series

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/dlclark/regexp2/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

var testTitlePatterns []*regexp2.Regexp

// PrependTitlePatternForTest runs re before the built-in title patterns until restore is called.
// It is not safe for concurrent use.
func PrependTitlePatternForTest(re *regexp2.Regexp) (restore func()) {
	previous := testTitlePatterns
	testTitlePatterns = append([]*regexp2.Regexp{re}, previous...)
	return func() { testTitlePatterns = previous }
}

// ParseTitle parses a release or file name as Sonarr's Parser.ParseTitle.
func ParseTitle(s *rx.Session, title string) (Info, bool) {
	if !validateTitle(s, title) {
		return Info{}, false
	}
	title = reverseTitle(s, title)
	release := removeFileExtension(s, title)
	release = strings.NewReplacer("【", "[", "】", "]").Replace(release)
	for _, replace := range preSubstitutionRegex {
		replace.TryReplace(s, &release)
	}
	simple := stripTitleWrappers(s, simpleTitleRegex.Replace(s, release))
	invalidRevision := false
	simple = s.ReplaceFunc(cleanQualityBracketsRegex, simple, func(m regexp2.Match) string {
		q := parseQualityName(s, m.String())
		invalidRevision = invalidRevision || q.invalidRevision
		if q.Quality != qualityUnknown {
			return ""
		}
		return m.String()
	})
	if invalidRevision {
		return Info{}, false
	}
	if m := s.Match(sixDigitAirDateRegex, simple); m != nil {
		month, day := rx.Group(m, "airmonth"), rx.Group(m, "airday")
		if month != "00" || day != "00" {
			date := "20" + rx.Group(m, "airyear") + "." + month + "." + day
			simple = strings.ReplaceAll(simple, rx.Group(m, "airdate"), date)
		}
	}

	for _, patterns := range [][]*regexp2.Regexp{testTitlePatterns, reportTitleRegex} {
		for _, re := range patterns {
			matches := s.Matches(re, simple)
			if len(matches) == 0 {
				continue
			}
			result, status := parseMatches(s, matches, release)
			switch status {
			case invalidMatch:
				return Info{}, false
			case tryNextPattern:
				continue
			}
			if result.FullSeason && strings.Contains(lowerInvariant(result.ReleaseTokens), "special") {
				result.FullSeason = false
				result.Special = true
			}
			result.Languages = parseLanguages(s, result.ReleaseTokens)
			result.Quality = parseQuality(s, title)
			if result.Quality.invalidRevision {
				return Info{}, false
			}
			result.ReleaseGroup = parseReleaseGroup(s, release)
			if subgroup := rx.Group(matches[0], "subgroup"); strings.TrimSpace(subgroup) != "" {
				result.ReleaseGroup = subgroup
			}
			hash := strings.Trim(rx.Group(matches[0], "hash"), "[]()")
			if hash != "1280x720" {
				result.ReleaseHash = hash
			}
			return result, true
		}
	}
	return Info{}, false
}

// ParsePath parses a forward-slash file path as Sonarr's Parser.ParsePath.
func ParsePath(s *rx.Session, filename string) (Info, bool) {
	file := path.Base(filename)
	dir := path.Base(path.Dir(filename))
	ext := path.Ext(file)
	for _, replace := range pathPreSubstitutionRegex {
		replace.TryReplace(s, &file)
	}
	result, ok := ParseTitle(s, file)
	episode := s.Match(simpleEpisodeNumberRegex, file)
	if episode != nil && (!ok || result.IsMiniSeries || result.isAbsoluteNumbering()) {
		if season := s.Match(seasonFolderRegex, dir); groupFound(season, "season") {
			episodes := rx.Captures(episode, "episode")
			first, firstOK := parseNumber(episodes[0])
			last, lastOK := parseNumber(episodes[len(episodes)-1])
			if !firstOK || !lastOK {
				return Info{}, false
			}
			pathTitle := fmt.Sprintf("S%sE%02d", rx.Group(season, "season"), first)
			if first != last {
				pathTitle += fmt.Sprintf("-E%02d", last)
			}
			if rx.Success(episode, "remaining") {
				pathTitle += " " + rx.Group(episode, "remaining")
			}
			return ParseTitle(s, pathTitle)
		}
	}
	if !ok {
		if number, valid := parseInt(strings.TrimSuffix(file, path.Ext(file))); valid {
			parsed, dirOK := ParseTitle(s, dir)
			if dirOK && slices.Contains(parsed.AbsoluteEpisodeNumbers, number) {
				parsed.AbsoluteEpisodeNumbers = []int{number}
				return parsed, true
			}
			if dirOK && slices.Contains(parsed.EpisodeNumbers, number) {
				parsed.EpisodeNumbers = []int{number}
				return parsed, true
			}
		}
		result, ok = ParseTitle(s, dir+" "+file)
	}
	if !ok {
		return ParseTitle(s, dir+ext)
	}
	return result, true
}

func parseSeasonFolder(s *rx.Session, folder string) (int, bool) {
	if m := s.Match(seasonFolderRegex, folder); groupFound(m, "season") {
		return parseNumber(rx.Group(m, "season"))
	}
	if result, ok := ParseTitle(s, folder); ok && result.FullSeason && len(result.SeasonNumbers) == 1 {
		return result.SeasonNumbers[0], true
	}
	return 0, false
}

func parseSeasonTitle(s *rx.Session, title string) (Info, bool) {
	release := removeFileExtension(s, title)
	if s.IsMatch(animeSpecialMarkerRegex, release) {
		return Info{}, false
	}
	seasonTitle := s.Replace(animeSeasonReleaseMetadataRegex, release, " ")
	seasonTitle = strings.TrimSpace(s.Replace(duplicateSpacesRegex, seasonTitle, " "))
	if seasonTitle == "" || strings.ContainsAny(seasonTitle, "[](){}") {
		return Info{}, false
	}
	quality := parseQuality(s, title)
	if quality.invalidRevision {
		return Info{}, false
	}
	return Info{
		ReleaseTitle: release, SeriesTitle: seasonTitle,
		SeriesTitleInfo: seriesTitleInfo{Title: seasonTitle, TitleWithoutYear: seasonTitle},
		FullSeason:      true, IsSeasonTitle: true,
		Languages: parseLanguages(s, release), Quality: quality, ReleaseGroup: parseReleaseGroup(s, release),
	}, true
}

func validateTitle(s *rx.Session, title string) bool {
	lower := lowerInvariant(title)
	if strings.Contains(lower, "password") && strings.Contains(lower, "yenc") {
		return false
	}
	if !strings.ContainsFunc(title, func(r rune) bool {
		return r <= 0xffff && (unicode.IsLetter(r) || unicode.IsDigit(r))
	}) {
		return false
	}
	base := removeFileExtension(s, title)
	for _, re := range rejectHashedReleasesRegexes {
		if s.IsMatch(re, base) {
			return false
		}
	}
	for _, re := range seasonFolderRegexes {
		if s.IsMatch(re, base) {
			return false
		}
	}
	return true
}
