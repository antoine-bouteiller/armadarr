package grabbing

import (
	"slices"
	"strings"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
)

// MatchStatus describes what the name identifies in the catalog.
type MatchStatus string

// Match outcomes distinguish uncertain attribution from complete coverage.
const (
	MatchNoTitle    MatchStatus = "no_title"
	MatchAmbiguous  MatchStatus = "ambiguous"
	MatchIncomplete MatchStatus = "incomplete"
	MatchUnique     MatchStatus = "unique"
)

// ParsedRelease preserves the kinds' distinct parser facts.
type ParsedRelease struct {
	Kind     library.MediaKind
	Movie    *parser.Movie
	Episode  *parser.Episode
	TimedOut []string
}

// ParseRelease parses only the offered name, without checking any catalog or fetch source.
func ParseRelease(name string, kind library.MediaKind) ParsedRelease {
	parsed := ParsedRelease{Kind: kind}
	switch kind {
	case library.MediaMovie:
		movie, ok := parser.ParseMovie(name)
		parsed.TimedOut = movie.TimedOut
		if ok {
			parsed.Movie = &movie
		}
	case library.MediaSeries:
		episode, ok := parser.ParseEpisode(name)
		parsed.TimedOut = episode.TimedOut
		if ok {
			parsed.Episode = &episode
		}
	}
	return parsed
}

// Quality returns the parsed quality, or its zero value if the name did not parse.
func (p ParsedRelease) Quality() parser.Quality {
	if p.Movie != nil {
		return p.Movie.Quality
	}
	if p.Episode != nil {
		return p.Episode.Quality
	}
	return parser.Quality{}
}

// ReleaseGroup returns the parsed release group, or an empty string if unknown.
func (p ParsedRelease) ReleaseGroup() string {
	if p.Movie != nil {
		return p.Movie.ReleaseGroup
	}
	if p.Episode != nil {
		return p.Episode.ReleaseGroup
	}
	return ""
}

// Languages returns the release's sorted ISO 639-1 base audio codes for the given title.
// The title can be the search target even when the release matched a different title.
func (p ParsedRelease) Languages(original string) []string {
	var ids []int
	var multi bool
	switch {
	case p.Movie != nil:
		ids, multi = p.Movie.AudioLanguages, p.Movie.MultiAudio
	case p.Episode != nil:
		ids, multi = p.Episode.AudioLanguages, p.Episode.MultiAudio
	default:
		return nil
	}
	base, _, _ := strings.Cut(strings.ToLower(original), "-")
	if len(base) != 2 {
		base = ""
	}
	var codes []string
	for _, id := range ids {
		code := parser.LanguageCode(parser.MediaKind(p.Kind), id)
		if id == parser.LanguageOriginal {
			code = base
		}
		if code != "" && !slices.Contains(codes, code) {
			codes = append(codes, code)
		}
	}
	if base != "" && (multi || len(codes) == 0) && !slices.Contains(codes, base) {
		codes = append(codes, base)
	}
	slices.Sort(codes)
	return codes
}

// CoveredEpisode pairs a library episode with its parent series and season.
type CoveredEpisode struct {
	library.Episode
	SeriesID     int32
	SeasonNumber int32
	Selected     bool
}

// MatchResult contains the parsed facts and canonical attribution, when known.
type MatchResult struct {
	Status   MatchStatus
	Kind     library.MediaKind
	Movie    *CatalogMovie
	Series   *CatalogSeries
	Episodes []CoveredEpisode
	Parsed   ParsedRelease
}

// Match identifies the library coverage the release name claims.
func (c *Catalog) Match(name string, kind library.MediaKind) MatchResult {
	return c.MatchParsed(ParseRelease(name, kind))
}

// MatchKinds identifies coverage across all media kinds admitted by a category.
func (c *Catalog) MatchKinds(name string, kinds ...library.MediaKind) MatchResult {
	if len(kinds) == 1 {
		return c.Match(name, kinds[0])
	}
	result := MatchResult{Status: MatchNoTitle}
	seen := make(map[library.MediaKind]bool, len(kinds))
	for _, kind := range kinds {
		if seen[kind] {
			continue
		}
		seen[kind] = true
		candidate := c.Match(name, kind)
		if candidate.Status == MatchNoTitle {
			continue
		}
		if result.Status != MatchNoTitle || candidate.Status == MatchAmbiguous {
			return MatchResult{Status: MatchAmbiguous}
		}
		result = candidate
	}
	return result
}

// MatchParsed matches previously parsed facts, so scoring can reuse the same parse.
func (c *Catalog) MatchParsed(p ParsedRelease) MatchResult {
	result := MatchResult{Status: MatchNoTitle, Kind: p.Kind, Parsed: p}
	switch {
	case p.Kind == library.MediaMovie && p.Movie != nil:
		c.matchMovie(&result)
	case p.Kind == library.MediaSeries && p.Episode != nil:
		c.matchSeries(&result)
	}
	return result
}

func (c *Catalog) matchMovie(result *MatchResult) {
	p := result.Parsed.Movie
	for _, title := range p.Titles {
		for _, movie := range c.moviesByName[parser.CleanTitle(parser.MediaMovie, title)] {
			if p.Year != 0 && movie.Year != nil && p.Year != int(*movie.Year) {
				continue
			}
			if result.Movie != nil && result.Movie != movie {
				result.Status, result.Movie = MatchAmbiguous, nil
				return
			}
			result.Status, result.Movie = MatchUnique, movie
		}
	}
}

func (c *Catalog) matchSeries(result *MatchResult) {
	parsed := result.Parsed.Episode
	titles := c.seriesByName[parser.CleanTitle(parser.MediaSeries, parsed.SeriesTitle)]
	if len(titles) == 0 {
		return
	}
	if len(titles) > 1 {
		result.Status = MatchAmbiguous
		return
	}
	show := titles[0]
	result.Series = show
	result.Status = MatchIncomplete
	if len(parsed.Episodes) > 0 || len(parsed.Absolutes) > 0 || parsed.AirDate != "" {
		ids, err := parser.MatchEpisodes(string(show.SeriesType), *parsed, c.parserEpisodes[show.ID])
		if err != nil {
			return
		}
		for _, id := range ids {
			result.Episodes = append(result.Episodes, *c.Episode(id))
		}
	} else if parsed.FullSeason && !parsed.IsPartialSeason && !parsed.IsSeasonExtra {
		result.Episodes = c.packEpisodes(show, parsed.Seasons)
	}
	if len(result.Episodes) > 0 {
		result.Status = MatchUnique
	}
}

func (c *Catalog) packEpisodes(show *CatalogSeries, seasons []int) []CoveredEpisode {
	var coverage []CoveredEpisode
	for _, number := range seasons {
		i := slices.IndexFunc(show.Seasons, func(season library.Season) bool { return int(season.Number) == number })
		if i < 0 || len(show.Seasons[i].Episodes) == 0 {
			return nil
		}
		for _, episode := range show.Seasons[i].Episodes {
			coverage = append(coverage, *c.Episode(episode.ID))
		}
	}
	return coverage
}
