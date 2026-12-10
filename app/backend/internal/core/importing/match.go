package importing

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
)

const (
	unmatchedFile    = "unmatched_file"
	ambiguousFile    = "ambiguous"
	multiEpisodeFile = "multi_episode_file"
	failedFile       = "import_failed"
)

type fileMatcher struct {
	catalog  *grabbing.Catalog
	movie    *grabbing.CatalogMovie
	series   *grabbing.CatalogSeries
	episodes []parser.CatalogEpisode
}

type fileMatch struct {
	Movie   *grabbing.CatalogMovie
	Series  *grabbing.CatalogSeries
	Episode *grabbing.CoveredEpisode
	Parsed  grabbing.ParsedRelease
}

func newFileMatcher(catalog *grabbing.Catalog, movieID, seriesID int32) (fileMatcher, error) {
	matcher := fileMatcher{catalog: catalog}
	if catalog != nil {
		if movieID != 0 && seriesID == 0 {
			matcher.movie = catalog.Movie(movieID)
			if matcher.movie != nil {
				return matcher, nil
			}
		}
		if movieID == 0 && seriesID != 0 {
			matcher.series = catalog.SeriesByID(seriesID)
			if matcher.series != nil {
				for _, season := range matcher.series.Seasons {
					for _, ep := range season.Episodes {
						episode := parser.CatalogEpisode{ID: ep.ID, Season: int(season.Number), Number: int(ep.Number), AiredAt: ep.AiredAt}
						if ep.AbsoluteNumber != nil {
							episode.Absolute = int(*ep.AbsoluteNumber)
						}
						matcher.episodes = append(matcher.episodes, episode)
					}
				}
				return matcher, nil
			}
		}
	}
	return fileMatcher{}, fmt.Errorf("linked title not in catalog (movie %d, series %d)", movieID, seriesID)
}

func (m fileMatcher) match(path string, assignment *int32) (fileMatch, string) {
	parsed, ok := parser.ParseEpisodePath(path)
	if len(parsed.Episodes) > 1 || len(parsed.Absolutes) > 1 || (len(parsed.Episodes) > 0 && len(parsed.Seasons) > 1) {
		return fileMatch{}, multiEpisodeFile
	}
	if m.movie != nil {
		return m.matchMovie(filepath.Base(path), assignment)
	}
	result := fileMatch{Parsed: grabbing.ParsedRelease{Kind: library.MediaSeries, TimedOut: parsed.TimedOut}}
	if ok {
		result.Parsed.Episode = &parsed
	}
	if assignment != nil {
		ep := m.catalog.Episode(*assignment)
		if ep == nil || ep.SeriesID != m.series.ID {
			return result, unmatchedFile
		}
		result.Series, result.Episode = m.series, ep
		return result, ""
	}
	if !ok {
		return result, unmatchedFile
	}
	candidate := m.catalog.MatchParsed(result.Parsed)
	if candidate.Status == grabbing.MatchAmbiguous {
		return result, ambiguousTitle(parser.MediaSeries, []string{parsed.SeriesTitle}, m.series.Title.Title, m.series.AlternateTitles)
	}
	if candidate.Series != nil && candidate.Series != m.series {
		return result, unmatchedFile
	}
	// The grab matcher can expand packs. Here a match must name an episode in the file.
	ids, err := parser.MatchEpisodes(string(m.series.SeriesType), parsed, m.episodes)
	if err != nil || len(ids) != 1 {
		return result, unmatchedFile
	}
	result.Series, result.Episode = m.series, m.catalog.Episode(ids[0])
	return result, ""
}

func (m fileMatcher) matchMovie(name string, assignment *int32) (fileMatch, string) {
	result := fileMatch{Parsed: grabbing.ParseRelease(name, library.MediaMovie)}
	if assignment != nil {
		if *assignment != 0 {
			return result, unmatchedFile
		}
		result.Movie = m.movie
		return result, ""
	}
	parsed := result.Parsed.Movie
	if parsed == nil || (parsed.Year != 0 && (m.movie.Year == nil || parsed.Year != int(*m.movie.Year))) {
		return result, unmatchedFile
	}
	candidate := m.catalog.MatchParsed(result.Parsed)
	if candidate.Status == grabbing.MatchAmbiguous {
		return result, ambiguousTitle(parser.MediaMovie, parsed.Titles, m.movie.Title.Title, m.movie.AlternateTitles)
	}
	if candidate.Movie != nil && candidate.Movie != m.movie {
		return result, unmatchedFile
	}
	result.Movie = m.movie
	return result, ""
}

// The grab matcher doesn't retain candidates on ambiguity. Import can only assign the link.
func ambiguousTitle(kind parser.MediaKind, parsed []string, linked string, aliases []string) string {
	for _, name := range parsed {
		clean := parser.CleanTitle(kind, name)
		if clean != "" && (parser.CleanTitle(kind, linked) == clean || slices.ContainsFunc(aliases, func(alias string) bool {
			return parser.CleanTitle(kind, alias) == clean
		})) {
			return ambiguousFile
		}
	}
	return unmatchedFile
}
