package library

import (
	"context"
	"fmt"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library/internal/sqlc"
)

// Overview summarizes the catalog: title counts, episodes with a file, and the newest titles.
type Overview struct {
	MovieCount, SeriesCount, EpisodeCount int32
	RecentlyAdded                         []RecentTitle // Newest first, at most 12.
}

// RecentTitle is a movie or series with the time it entered the catalog.
type RecentTitle struct {
	Kind       MediaKind
	ID         int32
	TMDBID     int32
	Title      string
	Year       *int32
	PosterPath *string
	AddedAt    time.Time
}

// GetOverview counts movies, series and episodes with a file and lists the newest titles, from one snapshot.
func (l *Library) GetOverview(ctx context.Context) (Overview, error) {
	var overview Overview
	err := l.store.readSnapshot(ctx, func(queries *sqlc.Queries) error {
		counts, err := queries.CountLibraryOverview(ctx)
		if err != nil {
			return fmt.Errorf("count library: %w", err)
		}
		rows, err := queries.ListRecentTitles(ctx)
		if err != nil {
			return fmt.Errorf("read recent titles: %w", err)
		}
		overview = Overview{
			MovieCount: counts.MovieCount, SeriesCount: counts.SeriesCount, EpisodeCount: counts.EpisodeCount,
			RecentlyAdded: make([]RecentTitle, 0, len(rows)),
		}
		for _, row := range rows {
			overview.RecentlyAdded = append(overview.RecentlyAdded, RecentTitle{
				Kind: MediaKind(row.Kind), ID: row.ID, TMDBID: row.TmdbID, Title: row.Title,
				Year: row.Year, PosterPath: row.PosterPath, AddedAt: row.AddedAt.Time,
			})
		}
		return nil
	})
	return overview, err
}
