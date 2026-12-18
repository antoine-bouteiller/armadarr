package grabbing

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
)

// CatalogMovie is a library movie with additional names used for matching and search.
type CatalogMovie struct {
	library.Movie
	AlternateTitles []string
}

// CatalogSeries is a library series with its seasons, episodes and additional names.
type CatalogSeries struct {
	library.Series
	AlternateTitles []string
}

// Catalog is the library data used for matching and evaluating releases.
type Catalog struct {
	movies         []CatalogMovie
	series         []CatalogSeries
	moviesByName   map[string][]*CatalogMovie
	seriesByName   map[string][]*CatalogSeries
	moviesByID     map[int32]*CatalogMovie
	seriesByID     map[int32]*CatalogSeries
	episodesByID   map[int32]*CoveredEpisode
	parserEpisodes map[int32][]parser.CatalogEpisode
}

// NewCatalog builds an in-memory snapshot from library titles and their coverage.
// Titles and their nested data are read-only for the lifetime of the snapshot.
func NewCatalog(movies []CatalogMovie, series []CatalogSeries) *Catalog {
	catalog := &Catalog{
		movies: slices.Clone(movies), series: slices.Clone(series),
		moviesByName:   make(map[string][]*CatalogMovie),
		seriesByName:   make(map[string][]*CatalogSeries),
		moviesByID:     make(map[int32]*CatalogMovie, len(movies)),
		seriesByID:     make(map[int32]*CatalogSeries, len(series)),
		episodesByID:   make(map[int32]*CoveredEpisode),
		parserEpisodes: make(map[int32][]parser.CatalogEpisode, len(series)),
	}
	for i := range catalog.movies {
		movie := &catalog.movies[i]
		catalog.moviesByID[movie.ID] = movie
		for name := range catalogNames(parser.MediaMovie, movie.Title.Title, movie.AlternateTitles) {
			catalog.moviesByName[name] = append(catalog.moviesByName[name], movie)
		}
	}
	for i := range catalog.series {
		show := &catalog.series[i]
		catalog.seriesByID[show.ID] = show
		for name := range catalogNames(parser.MediaSeries, show.Title.Title, show.AlternateTitles) {
			catalog.seriesByName[name] = append(catalog.seriesByName[name], show)
		}
		for _, season := range show.Seasons {
			for _, episode := range season.Episodes {
				catalog.episodesByID[episode.ID] = &CoveredEpisode{
					Episode: episode, SeriesID: show.ID, SeasonNumber: season.Number, Selected: season.Selected,
				}
				parsed := parser.CatalogEpisode{ID: episode.ID, Season: int(season.Number), Number: int(episode.Number), AiredAt: episode.AiredAt}
				if episode.AbsoluteNumber != nil {
					parsed.Absolute = int(*episode.AbsoluteNumber)
				}
				catalog.parserEpisodes[show.ID] = append(catalog.parserEpisodes[show.ID], parsed)
			}
		}
	}
	return catalog
}

// Movies returns the read-only movie snapshots.
func (c *Catalog) Movies() []CatalogMovie { return c.movies }

// Series returns the read-only series snapshots.
func (c *Catalog) Series() []CatalogSeries { return c.series }

// Movie returns the movie snapshot or nil if it no longer exists.
func (c *Catalog) Movie(id int32) *CatalogMovie { return c.moviesByID[id] }

// SeriesByID returns the series snapshot or nil if it no longer exists.
func (c *Catalog) SeriesByID(id int32) *CatalogSeries { return c.seriesByID[id] }

// Episode returns the episode snapshot or nil if it no longer exists.
func (c *Catalog) Episode(id int32) *CoveredEpisode { return c.episodesByID[id] }

func catalogNames(kind parser.MediaKind, title string, alternates []string) map[string]struct{} {
	names := make(map[string]struct{}, len(alternates)+1)
	for _, raw := range append([]string{title}, alternates...) {
		if name := parser.CleanTitle(kind, raw); name != "" {
			names[name] = struct{}{}
		}
	}
	return names
}

// LoadCatalog reads a consistent snapshot for matching and target selection. It loads the
// library's release-evaluation data in bulk, without loading issues, probes or subtitles.
func LoadCatalog(ctx context.Context, pool *pgxpool.Pool, now time.Time) (*Catalog, error) {
	var movies []CatalogMovie
	var series []CatalogSeries
	if err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(snapshot pgx.Tx) error {
		queries := sqlc.New(snapshot)
		files, err := readCatalogFiles(ctx, queries)
		if err != nil {
			return fmt.Errorf("read files: %w", err)
		}
		movies, err = readCatalogMovies(ctx, queries, files, now.UTC())
		if err != nil {
			return fmt.Errorf("read movies: %w", err)
		}
		series, err = readCatalogSeries(ctx, queries)
		if err != nil {
			return fmt.Errorf("read series: %w", err)
		}
		if err := readCatalogSeasons(ctx, queries, series, files, now); err != nil {
			return fmt.Errorf("read seasons: %w", err)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("load grabbing catalog: %w", err)
	}
	return NewCatalog(movies, series), nil
}

func readCatalogFiles(ctx context.Context, queries *sqlc.Queries) (map[int32]*library.MediaFile, error) {
	rows, err := queries.CatalogFiles(ctx)
	if err != nil {
		return nil, err
	}
	files := make(map[int32]*library.MediaFile, len(rows))
	for _, row := range rows {
		files[row.ID] = &library.MediaFile{
			ID: row.ID, Path: row.Path, SizeBytes: row.SizeBytes, ModifiedAt: row.ModifiedAt,
			Quality: string(row.Quality), QualityRevision: row.QualityRevision,
			ReleaseGroup: row.ReleaseGroup, Edition: row.Edition, SceneName: row.SceneName,
		}
	}
	return files, nil
}

func readCatalogMovies(ctx context.Context, queries *sqlc.Queries, files map[int32]*library.MediaFile, today time.Time) ([]CatalogMovie, error) {
	rows, err := queries.CatalogMovies(ctx, today)
	if err != nil {
		return nil, err
	}
	movies := make([]CatalogMovie, 0, len(rows))
	for _, row := range rows {
		movie := CatalogMovie{
			Movie: library.Movie{
				Title: library.Title{
					ID: row.ID, TMDBID: row.TmdbID, IMDbID: row.ImdbID, Title: row.Title,
					Year: row.Year, Overview: row.Overview, PosterPath: row.PosterPath, RuntimeMinutes: row.RuntimeMinutes,
					TMDBRating: row.TmdbRating, TMDBVotes: row.TmdbVotes, OriginalLanguage: string(row.EffectiveLanguage),
					TMDBOriginalLanguage: string(row.OriginalLanguage), OriginalLanguageOverride: row.OriginalLanguageOverride,
					Path: row.Path, QualityProfileID: row.QualityProfileID, AddedAt: row.AddedAt, RefreshedAt: row.RefreshedAt,
				},
				MinimumAvailability: library.MinimumAvailability(row.MinimumAvailability), InCinemasOn: row.InCinemasOn,
				DigitalReleaseOn: row.DigitalReleaseOn, PhysicalReleaseOn: row.PhysicalReleaseOn, Available: row.Available,
			},
			AlternateTitles: row.AlternateTitles,
		}
		if row.FileID != nil {
			movie.File = files[*row.FileID]
		}
		movie.HasFile = movie.File != nil
		movie.Missing = movie.Available && !movie.HasFile
		movies = append(movies, movie)
	}
	return movies, nil
}

func readCatalogSeries(ctx context.Context, queries *sqlc.Queries) ([]CatalogSeries, error) {
	rows, err := queries.CatalogSeries(ctx)
	if err != nil {
		return nil, err
	}
	series := make([]CatalogSeries, 0, len(rows))
	for _, row := range rows {
		series = append(series, CatalogSeries{
			Series: library.Series{
				Title: library.Title{
					ID: row.ID, TMDBID: row.TmdbID, IMDbID: row.ImdbID, Title: row.Title,
					Year: row.Year, Overview: row.Overview, PosterPath: row.PosterPath, RuntimeMinutes: row.RuntimeMinutes,
					TMDBRating: row.TmdbRating, TMDBVotes: row.TmdbVotes, OriginalLanguage: string(row.EffectiveLanguage),
					TMDBOriginalLanguage: string(row.OriginalLanguage), OriginalLanguageOverride: row.OriginalLanguageOverride,
					Path: row.Path, QualityProfileID: row.QualityProfileID, AddedAt: row.AddedAt, RefreshedAt: row.RefreshedAt,
				},
				TVDBID: row.TvdbID, Status: library.SeriesStatus(row.Status), SeriesType: library.SeriesType(row.SeriesType),
				SeasonFolder: row.SeasonFolder,
			},
			AlternateTitles: row.AlternateTitles,
		})
	}
	return series, nil
}

func readCatalogSeasons(ctx context.Context, queries *sqlc.Queries, series []CatalogSeries, files map[int32]*library.MediaFile, now time.Time) error {
	rows, err := queries.CatalogSeasons(ctx)
	if err != nil {
		return err
	}
	byID := make(map[int32]*CatalogSeries, len(series))
	for i := range series {
		byID[series[i].ID] = &series[i]
	}
	for _, row := range rows {
		show := byID[row.SeriesID]
		if n := len(show.Seasons); n == 0 || show.Seasons[n-1].Number != row.SeasonNumber {
			show.Seasons = append(show.Seasons, library.Season{Number: row.SeasonNumber, Selected: row.Selected})
		}
		if row.EpisodeID != nil {
			episode := library.Episode{
				ID: *row.EpisodeID, TVDBID: *row.TvdbID, Number: *row.EpisodeNumber, AbsoluteNumber: row.AbsoluteNumber,
				Title: *row.Title, Overview: *row.Overview, AiredAt: row.AiredAt, RuntimeMinutes: row.RuntimeMinutes,
			}
			if row.MediaFileID != nil {
				episode.File = files[*row.MediaFileID]
			}
			season := &show.Seasons[len(show.Seasons)-1]
			season.Episodes = append(season.Episodes, episode)
		}
	}
	for i := range series {
		setCatalogAvailability(&series[i], now)
	}
	return nil
}

func setCatalogAvailability(show *CatalogSeries, now time.Time) {
	var totalAired, totalWithFile int
	for i := range show.Seasons {
		season := &show.Seasons[i]
		var aired, withFile int
		for j := range season.Episodes {
			episode := &season.Episodes[j]
			if episode.AiredAt == nil || episode.AiredAt.After(now) {
				continue
			}
			aired++
			if episode.File != nil {
				withFile++
			} else {
				episode.Missing = season.Selected
			}
		}
		season.Availability = catalogAvailability(aired, withFile)
		if season.Selected {
			totalAired += aired
			totalWithFile += withFile
		}
	}
	show.Availability = catalogAvailability(totalAired, totalWithFile)
	if show.Availability == library.Upcoming && show.Status == library.SeriesEnded {
		show.Availability = library.Available
	}
}

func catalogAvailability(aired, withFile int) library.Availability {
	switch {
	case aired == 0:
		return library.Upcoming
	case withFile == aired:
		return library.Available
	case withFile == 0:
		return library.Missing
	default:
		return library.Partial
	}
}
