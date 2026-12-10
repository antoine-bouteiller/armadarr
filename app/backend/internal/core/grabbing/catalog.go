package grabbing

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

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
		files, err := readCatalogFiles(ctx, snapshot)
		if err != nil {
			return fmt.Errorf("read files: %w", err)
		}
		movies, err = readCatalogMovies(ctx, snapshot, files, now.UTC())
		if err != nil {
			return fmt.Errorf("read movies: %w", err)
		}
		series, err = readCatalogSeries(ctx, snapshot)
		if err != nil {
			return fmt.Errorf("read series: %w", err)
		}
		if err := readCatalogSeasons(ctx, snapshot, series, files, now); err != nil {
			return fmt.Errorf("read seasons: %w", err)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("load grabbing catalog: %w", err)
	}
	return NewCatalog(movies, series), nil
}

func readCatalogFiles(ctx context.Context, tx pgx.Tx) (map[int32]*library.MediaFile, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, path, size_bytes, modified_at, quality, quality_revision, release_group, edition, scene_name
		FROM media_files`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	files := make(map[int32]*library.MediaFile)
	for rows.Next() {
		file := new(library.MediaFile)
		if err := rows.Scan(&file.ID, &file.Path, &file.SizeBytes, &file.ModifiedAt, &file.Quality, &file.QualityRevision,
			&file.ReleaseGroup, &file.Edition, &file.SceneName); err != nil {
			return nil, err
		}
		files[file.ID] = file
	}
	return files, rows.Err()
}

func readCatalogMovies(ctx context.Context, tx pgx.Tx, files map[int32]*library.MediaFile, today time.Time) ([]CatalogMovie, error) {
	// Use the same UTC release thresholds as the library's movie read, including the
	// 90-day fallback only when neither digital nor physical release is known.
	rows, err := tx.Query(ctx, `
		SELECT m.id, m.tmdb_id, m.imdb_id, m.title, m.year, m.overview, m.poster_path, m.runtime_minutes,
		       m.tmdb_rating, m.tmdb_votes, COALESCE(m.original_language_override, m.original_language), m.original_language,
		       COALESCE(m.original_language_override::text, ''), m.path, m.quality_profile_id, m.added_at, m.refreshed_at,
		       m.minimum_availability, m.in_cinemas_on, m.digital_release_on, m.physical_release_on, f.id,
		       COALESCE(m.minimum_availability = 'announced'
		             OR (m.minimum_availability = 'in_cinemas' AND m.in_cinemas_on <= $1::date)
		             OR COALESCE(LEAST(m.digital_release_on, m.physical_release_on), m.in_cinemas_on + 90) <= $1::date, FALSE),
		       ARRAY(SELECT a.title FROM movie_alternate_titles a WHERE a.movie_id = m.id ORDER BY a.clean_title)
		FROM movies m LEFT JOIN media_files f ON f.movie_id = m.id
		ORDER BY m.title, m.id`, today)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (CatalogMovie, error) {
		var movie CatalogMovie
		var fileID *int32
		err := row.Scan(&movie.ID, &movie.TMDBID, &movie.IMDbID, &movie.Title.Title, &movie.Year, &movie.Overview, &movie.PosterPath, &movie.RuntimeMinutes,
			&movie.TMDBRating, &movie.TMDBVotes, &movie.OriginalLanguage, &movie.TMDBOriginalLanguage, &movie.OriginalLanguageOverride, &movie.Path, &movie.QualityProfileID, &movie.AddedAt, &movie.RefreshedAt,
			&movie.MinimumAvailability, &movie.InCinemasOn, &movie.DigitalReleaseOn, &movie.PhysicalReleaseOn, &fileID, &movie.Available, &movie.AlternateTitles)
		if fileID != nil {
			movie.File = files[*fileID]
		}
		movie.HasFile = movie.File != nil
		movie.Missing = movie.Available && !movie.HasFile
		return movie, err
	})
}

func readCatalogSeries(ctx context.Context, tx pgx.Tx) ([]CatalogSeries, error) {
	rows, err := tx.Query(ctx, `
		SELECT s.id, s.tmdb_id, s.imdb_id, s.title, s.year, s.overview, s.poster_path, s.runtime_minutes,
		       s.tmdb_rating, s.tmdb_votes, COALESCE(s.original_language_override, s.original_language), s.original_language,
		       COALESCE(s.original_language_override::text, ''), s.path, s.quality_profile_id, s.added_at, s.refreshed_at,
		       s.tvdb_id, s.status, s.series_type, s.season_folder,
		       ARRAY(SELECT a.title FROM series_alternate_titles a WHERE a.series_id = s.id ORDER BY a.clean_title)
		FROM series s
		ORDER BY s.title, s.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (CatalogSeries, error) {
		var s CatalogSeries
		err := row.Scan(&s.ID, &s.TMDBID, &s.IMDbID, &s.Title.Title, &s.Year, &s.Overview, &s.PosterPath, &s.RuntimeMinutes,
			&s.TMDBRating, &s.TMDBVotes, &s.OriginalLanguage, &s.TMDBOriginalLanguage, &s.OriginalLanguageOverride, &s.Path, &s.QualityProfileID, &s.AddedAt, &s.RefreshedAt,
			&s.TVDBID, &s.Status, &s.SeriesType, &s.SeasonFolder, &s.AlternateTitles)
		return s, err
	})
}

func readCatalogSeasons(ctx context.Context, tx pgx.Tx, series []CatalogSeries, files map[int32]*library.MediaFile, now time.Time) error {
	rows, err := tx.Query(ctx, `
		SELECT s.series_id, s.season_number, s.selected, e.id, e.tvdb_id, e.episode_number, e.absolute_number,
		       e.title, e.overview, e.aired_at, e.runtime_minutes, e.media_file_id
		FROM seasons s LEFT JOIN episodes e USING (series_id, season_number)
		ORDER BY s.series_id, s.season_number, e.episode_number`)
	if err != nil {
		return err
	}
	defer rows.Close()
	byID := make(map[int32]*CatalogSeries, len(series))
	for i := range series {
		byID[series[i].ID] = &series[i]
	}
	for rows.Next() {
		var seriesID, number int32
		var selected bool
		var id, tvdbID, episodeNumber, absolute, runtime, fileID *int32
		var title, overview *string
		var airedAt *time.Time
		if err := rows.Scan(&seriesID, &number, &selected, &id, &tvdbID, &episodeNumber, &absolute,
			&title, &overview, &airedAt, &runtime, &fileID); err != nil {
			return err
		}
		show := byID[seriesID]
		if n := len(show.Seasons); n == 0 || show.Seasons[n-1].Number != number {
			show.Seasons = append(show.Seasons, library.Season{Number: number, Selected: selected})
		}
		if id != nil {
			episode := library.Episode{
				ID: *id, TVDBID: *tvdbID, Number: *episodeNumber, AbsoluteNumber: absolute,
				Title: *title, Overview: *overview, AiredAt: airedAt, RuntimeMinutes: runtime,
			}
			if fileID != nil {
				episode.File = files[*fileID]
			}
			season := &show.Seasons[len(show.Seasons)-1]
			season.Episodes = append(season.Episodes, episode)
		}
	}
	if err := rows.Err(); err != nil {
		return err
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
