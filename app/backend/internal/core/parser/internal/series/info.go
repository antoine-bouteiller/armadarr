package series

import (
	"fmt"
	"slices"
	"strings"
)

// Info is the episode, season or air date and release metadata extracted from a Sonarr parse.
type Info struct {
	ReleaseTitle                  string
	SeriesTitle                   string
	SeriesTitleInfo               seriesTitleInfo
	Quality                       QualityModel
	SeasonNumber                  int
	SeasonNumbers                 []int
	EpisodeNumbers                []int
	AbsoluteEpisodeNumbers        []int
	SpecialAbsoluteEpisodeNumbers []float64
	AirDate                       string
	Languages                     []int
	AudioLanguages                []int
	MultiAudio                    bool
	FullSeason                    bool
	IsPartialSeason               bool
	IsSeasonExtra                 bool
	IsSeasonTitle                 bool
	IsSplitEpisode                bool
	IsMiniSeries                  bool
	Special                       bool
	ReleaseGroup                  string
	ReleaseHash                   string
	SeasonPart                    int
	ReleaseTokens                 string
	DailyPart                     *int
}

type seriesTitleInfo struct {
	Title            string
	TitleWithoutYear string
	Year             int
	AllTitles        []string
}

func (i Info) firstSeason() int {
	if len(i.SeasonNumbers) > 0 {
		return i.SeasonNumbers[0]
	}
	return 0
}

func (i Info) isDaily() bool { return strings.TrimSpace(i.AirDate) != "" }

func (i Info) isAbsoluteNumbering() bool { return len(i.AbsoluteEpisodeNumbers) > 0 }

func (i Info) isMultiSeason() bool { return len(i.SeasonNumbers) > 1 }

func (i Info) isPossibleSpecialEpisode() bool {
	blankTitle := strings.TrimSpace(i.SeriesTitle) == ""
	return !i.isDaily() && blankTitle && (len(i.EpisodeNumbers) == 0 || len(i.SeasonNumbers) > 0 && i.firstSeason() == 0) ||
		!blankTitle && i.Special || i.isEpisodeZero()
}

func (i Info) isPossibleSceneSeasonSpecial() bool { return i.firstSeason() != 0 && i.isEpisodeZero() }

func (i Info) isEpisodeZero() bool { return len(i.EpisodeNumbers) == 1 && i.EpisodeNumbers[0] == 0 }

const (
	releaseUnknown = iota
	releaseSingleEpisode
	releaseMultiEpisode
	releaseSeasonPack
	releaseMultiSeasonPack
)

// ReleaseType reports Sonarr's release-type enumeration used by custom formats.
func (i Info) ReleaseType() int {
	switch n := max(len(i.EpisodeNumbers), len(i.AbsoluteEpisodeNumbers)); {
	case n > 1:
		return releaseMultiEpisode
	case n == 1:
		return releaseSingleEpisode
	case i.FullSeason && i.isMultiSeason():
		return releaseMultiSeasonPack
	case i.FullSeason:
		return releaseSeasonPack
	default:
		return releaseUnknown
	}
}

// String formats the episode and quality as Sonarr's ParsedEpisodeInfo.ToString.
func (i Info) String() string {
	episode := "[Unknown Episode]"
	switch {
	case i.isDaily() && len(i.EpisodeNumbers) == 0:
		episode = i.AirDate
	case i.FullSeason:
		episode = "[Unknown Season]"
		if len(i.SeasonNumbers) > 0 {
			episode = formatSeasons(i.SeasonNumbers)
		}
	case len(i.EpisodeNumbers) > 0:
		episode = fmt.Sprintf("S%02dE%s", i.firstSeason(), joinNumbers(i.EpisodeNumbers, 2, "-"))
	case i.isAbsoluteNumbering():
		episode = joinNumbers(i.AbsoluteEpisodeNumbers, 3, "-")
	case i.Special && i.firstSeason() != 0:
		episode = fmt.Sprintf("[Unknown Season %02d Special]", i.firstSeason())
	case i.Special:
		episode = "[Unknown Special]"
	}
	quality := ""
	if q := i.Quality; q.Quality.Name != "" {
		quality = fmt.Sprintf("%s v%d", q.Quality.Name, q.Revision.Version)
		if q.Revision.Real > 0 {
			quality += fmt.Sprintf(" Real:%d", q.Revision.Real)
		}
	}
	return fmt.Sprintf("%s - %s %s", i.SeriesTitle, episode, quality)
}

func formatSeasons(seasons []int) string {
	seasons = slices.Clone(seasons)
	slices.Sort(seasons)
	seasons = slices.Compact(seasons)
	first, last := seasons[0], seasons[len(seasons)-1]
	if len(seasons) == 1 {
		return fmt.Sprintf("Season %02d", first)
	}
	if last-first+1 == len(seasons) {
		return fmt.Sprintf("Seasons %02d-%02d", first, last)
	}
	return "Seasons " + joinNumbers(seasons, 2, ", ")
}

func joinNumbers(numbers []int, width int, sep string) string {
	parts := make([]string, len(numbers))
	for j, n := range numbers {
		parts[j] = fmt.Sprintf("%0*d", width, n)
	}
	return strings.Join(parts, sep)
}
