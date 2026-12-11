package library

import (
	"context"
	"fmt"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library/internal/sqlc"
)

// CatalogTitle is the catalog's metadata and availability without files or issues.
type CatalogTitle struct {
	Title
	Availability Availability
	TVDBID       int32
	SeriesStatus SeriesStatus
}

// CatalogTitles returns the existing titles among the given TMDB IDs.
func (l *Library) CatalogTitles(ctx context.Context, kind MediaKind, tmdbIDs []int32) (map[int32]CatalogTitle, error) {
	result := make(map[int32]CatalogTitle)
	if len(tmdbIDs) == 0 {
		return result, nil
	}
	switch kind {
	case MediaMovie:
		movies, err := readMovies(ctx, l.store.queries, l.now(), nil, tmdbIDs)
		if err != nil {
			return nil, err
		}
		for _, movie := range movies {
			availability := Upcoming
			if movie.HasFile {
				availability = Available
			} else if movie.Missing {
				availability = Missing
			}
			result[movie.TMDBID] = CatalogTitle{Title: movie.Title, Availability: availability}
		}
	case MediaSeries:
		series, err := readSeries(ctx, l.store.queries, l.now(), nil, tmdbIDs)
		if err != nil {
			return nil, err
		}
		for _, show := range series {
			result[show.TMDBID] = CatalogTitle{Title: show.Title, Availability: show.Availability, TVDBID: show.TVDBID, SeriesStatus: show.Status}
		}
	default:
		return nil, fmt.Errorf("%w: unknown media kind %q", ErrInvalidArgument, kind)
	}
	return result, nil
}

// CatalogTitleIDs finds catalog matches without loading their metadata or computing availability.
func (l *Library) CatalogTitleIDs(ctx context.Context, kind MediaKind, tmdbIDs []int32) (map[int]int32, error) {
	if len(tmdbIDs) == 0 {
		return nil, nil
	}
	return l.store.titleIDs(ctx, kind, tmdbIDs)
}

// SeasonSummary carries only the aired-order data needed on the title page.
type SeasonSummary struct {
	Number       int32
	Selected     bool
	Availability Availability
	EpisodeCount int32
	NextAirDate  *time.Time
}

// CatalogSeasonSummaries reads every season and its episode coverage without reading files.
func (l *Library) CatalogSeasonSummaries(ctx context.Context, seriesID int32) ([]SeasonSummary, error) {
	now := l.now()
	rows, err := l.store.queries.ListCatalogSeasonSummaries(ctx, sqlc.ListCatalogSeasonSummariesParams{SeriesID: seriesID, AsOf: dbTimestamp(&now)})
	if err != nil {
		return nil, fmt.Errorf("read season summaries of series %d: %w", seriesID, err)
	}
	seasons := make([]SeasonSummary, 0, len(rows))
	for _, row := range rows {
		seasons = append(seasons, SeasonSummary{
			Number: row.SeasonNumber, Selected: row.Selected, Availability: episodeCoverage(row.Aired, row.WithFile),
			EpisodeCount: row.EpisodeCount, NextAirDate: nullableTime(row.NextAirDate.Time, row.NextAirDate.Valid),
		})
	}
	return seasons, nil
}

// TMDBLanguage returns the provider locale for a metadata language code.
func TMDBLanguage(code string) (string, error) {
	language, err := lookupMetadataLanguage(code)
	return language.tmdb, err
}
