package parser

import (
	"errors"
	"time"
)

// CatalogEpisode is an episode of the catalogued series a name is matched against.
type CatalogEpisode struct {
	ID       int32
	Season   int
	Number   int
	Absolute int // 0 when none
	AiredAt  *time.Time
}

// ErrNoMatch reports a name whose episodes are not all in the catalog.
var ErrNoMatch = errors.New("episodes not in the catalog")

// The catalog stores the end of an air date in UTC−12, so this shift gives back the date.
const airDateShift = 36 * time.Hour

// MatchEpisodes returns the ids of every episode e names, or ErrNoMatch. It tries the absolute
// numbers of an anime series, then the air date of a daily series, then season and episode
// numbers of a name listing one season, and keeps the first that finds every number the name lists.
func MatchEpisodes(seriesType string, episode Episode, catalog []CatalogEpisode) ([]int32, error) {
	if seriesType == "anime" {
		if ids, ok := matchAll(episode.Absolutes, catalog, func(c CatalogEpisode, n int) bool { return c.Absolute != 0 && c.Absolute == n }); ok {
			return ids, nil
		}
	}
	if seriesType == "daily" && episode.AirDate != "" {
		if id, ok := matchAirDate(episode.AirDate, catalog); ok {
			return []int32{id}, nil
		}
	}
	if len(episode.Seasons) == 1 {
		if ids, ok := matchAll(episode.Episodes, catalog, func(c CatalogEpisode, n int) bool {
			return c.Season == episode.Seasons[0] && c.Number == n
		}); ok {
			return ids, nil
		}
	}
	return nil, ErrNoMatch
}

func matchAll(numbers []int, catalog []CatalogEpisode, predicate func(CatalogEpisode, int) bool) ([]int32, bool) {
	if len(numbers) == 0 {
		return nil, false
	}
	ids := make([]int32, 0, len(numbers))
	for _, n := range numbers {
		found := false
		for _, c := range catalog {
			if predicate(c, n) {
				ids = append(ids, c.ID)
				found = true
				break
			}
		}
		if !found {
			return nil, false
		}
	}
	return ids, true
}

// matchAirDate finds the one episode aired on date. Two episodes on the same date are ambiguous,
// so neither matches.
func matchAirDate(date string, catalog []CatalogEpisode) (int32, bool) {
	var match int32
	count := 0
	for _, c := range catalog {
		if c.AiredAt != nil && c.AiredAt.Add(-airDateShift).UTC().Format(time.DateOnly) == date {
			match = c.ID
			count++
		}
	}
	return match, count == 1
}
