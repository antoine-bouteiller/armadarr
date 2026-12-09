package series

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dlclark/regexp2/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

type matchStatus int

const (
	matched matchStatus = iota
	tryNextPattern
	invalidMatch
)

var shortMonths = map[string]int{
	"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6,
	"jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12,
}

var titleSeparators = strings.NewReplacer(".", " ", "_", " ")

func parseMatches(session *rx.Session, matches []*regexp2.Match, release string) (Info, matchStatus) {
	first := matches[0]
	series := titleSeparators.Replace(rx.Group(first, "title"))
	series = strings.Trim(session.Replace(requestInfoRegex, series, ""), " ")
	year, _ := parseInt(rx.Group(first, "airyear"))
	end := groupEnd(first, "title")
	result := Info{ReleaseTitle: release, SeasonNumbers: []int{0}}
	if year < 1900 {
		status := parseNumberedMatches(matches, &result, &end)
		if status != matched {
			return Info{}, status
		}
	} else {
		date, ok := parseAirDate(first, year)
		if !ok {
			return Info{}, invalidMatch
		}
		end = max(end, groupEnd(first, "airyear"), groupEnd(first, "airmonth"), groupEnd(first, "airday"))
		result.AirDate = date
		if rx.Success(first, "part") {
			part, valid := parseInt(rx.Group(first, "part"))
			if !valid {
				return Info{}, invalidMatch
			}
			result.DailyPart = &part
		}
	}

	result.ReleaseTokens = release
	if runes := []rune(release); end < len(runes) {
		result.ReleaseTokens = string(runes[end:])
	}
	result.SeriesTitle = series
	var ok bool
	result.SeriesTitleInfo, ok = getSeriesTitleInfo(session, series, first)
	if !ok {
		return Info{}, invalidMatch
	}
	result.SeasonNumber = result.firstSeason()
	return result, matched
}

func parseNumberedMatches(matches []*regexp2.Match, result *Info, end *int) matchStatus {
	first := matches[0]
	for _, match := range matches {
		episodes, absolute := rx.Captures(match, "episode"), rx.Captures(match, "absoluteepisode")
		if len(episodes) > 0 {
			start, startOK := parseNumber(episodes[0])
			last, lastOK := parseNumber(episodes[len(episodes)-1])
			if !startOK || !lastOK {
				return invalidMatch
			}
			if start > last {
				return tryNextPattern
			}
			result.EpisodeNumbers = numbersBetween(start, last)
			*end = max(*end, groupEnd(match, "episode"))
			result.Special = result.Special || rx.Success(match, "special")
			result.IsSplitEpisode = result.IsSplitEpisode || rx.Success(match, "splitepisode")
		}
		if len(absolute) > 0 {
			status := parseAbsoluteNumbers(match, absolute, result)
			if status != matched {
				return status
			}
			*end = max(*end, groupEnd(match, "absoluteepisode"))
		}
		if len(episodes) == 0 && len(absolute) == 0 {
			result.IsSeasonExtra = strings.TrimSpace(rx.Group(first, "extras")) != ""
			part := rx.Group(first, "seasonpart")
			switch {
			case strings.TrimSpace(part) != "":
				n, ok := parseInt(part)
				if !ok {
					return invalidMatch
				}
				result.SeasonPart = n
				result.IsPartialSeason = true
			case rx.Success(first, "special"):
				result.Special = true
			default:
				// Preserve Sonarr's FullSeason flag on extras outside the explicit list syntax.
				result.FullSeason = !result.IsSeasonExtra || !rx.Success(first, "seasonlist")
			}
		}
		if len(episodes) == 2 && rx.Success(first, "episodecount") && episodes[1] == rx.Group(first, "episodecount") {
			result.EpisodeNumbers = nil
			result.FullSeason = true
		}
	}

	var seasons []int
	if group := first.GroupByName("season"); group != nil {
		for _, c := range group.Captures {
			if season, ok := parseInt(c.String()); ok {
				seasons = append(seasons, season)
				*end = max(*end, c.RuneIndex+c.RuneLength)
			}
		}
	}
	slices.Sort(seasons)
	seasons = slices.Compact(seasons)
	switch len(seasons) {
	case 0:
		if !result.isAbsoluteNumbering() && len(result.EpisodeNumbers) > 0 {
			result.SeasonNumbers = []int{1}
			result.IsMiniSeries = true
		}
	case 2:
		if rx.Success(first, "seasonlist") {
			result.SeasonNumbers = seasons
		} else {
			result.SeasonNumbers = numbersBetween(seasons[0], seasons[1])
		}
	default:
		result.SeasonNumbers = seasons
	}
	return matched
}

func parseAbsoluteNumbers(match *regexp2.Match, absolute []string, result *Info) matchStatus {
	first, err := strconv.ParseFloat(convertToNumerals(absolute[0]), 64)
	if err != nil {
		return invalidMatch
	}
	last, err := strconv.ParseFloat(convertToNumerals(absolute[len(absolute)-1]), 64)
	if err != nil {
		return invalidMatch
	}
	if first > last {
		return tryNextPattern
	}
	if first != float64(int(first)) || last != float64(int(last)) {
		if len(absolute) != 1 {
			return tryNextPattern
		}
		result.SpecialAbsoluteEpisodeNumbers = []float64{first}
		result.Special = true
	} else {
		result.AbsoluteEpisodeNumbers = numbersBetween(int(first), int(last))
		result.Special = result.Special || rx.Success(match, "special")
	}
	return matched
}

func numbersBetween(first, last int) []int {
	numbers := make([]int, last-first+1)
	for i := range numbers {
		numbers[i] = first + i
	}
	return numbers
}

func parseAirDate(match *regexp2.Match, year int) (string, bool) {
	var month, day int
	switch {
	case rx.Success(match, "ambiguousairmonth") && rx.Success(match, "ambiguousairday"):
		month, _ = parseInt(rx.Group(match, "ambiguousairmonth"))
		day, _ = parseInt(rx.Group(match, "ambiguousairday"))
		if month <= 12 && day <= 12 {
			return "", false
		}
	case rx.Success(match, "shortairmonth"):
		month = shortMonths[lowerInvariant(rx.Group(match, "shortairmonth"))]
		day, _ = parseInt(rx.Group(match, "airday"))
	default:
		month, _ = parseInt(rx.Group(match, "airmonth"))
		day, _ = parseInt(rx.Group(match, "airday"))
	}
	if month > 12 {
		month, day = day, month
	}
	date := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if date.Year() != year || int(date.Month()) != month || date.Day() != day {
		return "", false
	}
	y, mo, d := time.Now().AddDate(0, 0, 14).Date()
	if date.After(time.Date(y, mo, d, 0, 0, 0, 0, time.UTC)) || (year < 1970 && strings.TrimSpace(rx.Group(match, "titleyear")) == "") {
		return "", false
	}
	return date.Format(time.DateOnly), true
}

func getSeriesTitleInfo(session *rx.Session, series string, first *regexp2.Match) (seriesTitleInfo, bool) {
	result := seriesTitleInfo{Title: series, TitleWithoutYear: series}
	if m := session.Match(yearInTitleRegex, series); m != nil {
		result.TitleWithoutYear = rx.Group(m, "title")
		var ok bool
		result.Year, ok = parseInt(rx.Group(m, "year"))
		if !ok {
			return seriesTitleInfo{}, false
		}
	}
	if m := session.Match(titleComponentsRegex, result.TitleWithoutYear); m != nil {
		result.AllTitles = rx.Captures(m, "title")
	} else if titles := rx.Captures(first, "title"); len(titles) > 1 {
		for _, title := range titles {
			result.AllTitles = append(result.AllTitles, titleSeparators.Replace(title))
		}
	}
	return result, true
}
