package library

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
)

var addDefaultsKey = settings.JSON[AddDefaults]("library.add_defaults")

// MinimumAvailability is the earliest release stage at which a movie is wanted.
type MinimumAvailability string

// The supported minimum availability stages.
const (
	AvailabilityAnnounced MinimumAvailability = "announced"
	AvailabilityInCinemas MinimumAvailability = "in_cinemas"
	AvailabilityReleased  MinimumAvailability = "released"
)

// AddDefaults holds the settings for newly catalogued movies and series.
type AddDefaults struct {
	Movie  MovieDefaults  `json:"movie"`
	Series SeriesDefaults `json:"series"`
}

// MovieDefaults holds movie add settings. A zero ID is unset.
type MovieDefaults struct {
	RootFolderID        int32               `json:"root_folder_id,omitempty"`
	QualityProfileID    int32               `json:"quality_profile_id,omitempty"`
	MinimumAvailability MinimumAvailability `json:"minimum_availability,omitempty"`
}

// SeriesDefaults holds series add settings. A zero ID or nil SeasonFolder is unset.
type SeriesDefaults struct {
	RootFolderID     int32 `json:"root_folder_id,omitempty"`
	QualityProfileID int32 `json:"quality_profile_id,omitempty"`
	SeasonFolder     *bool `json:"season_folder,omitempty"`
}

// RootFolder identifies a registered directory and counts its catalogued titles.
type RootFolder struct {
	ID         int32
	Kind       MediaKind
	Path       string
	TitleCount int64
}

// Store reads and writes the PostgreSQL catalog.
type Store struct {
	pool     *pgxpool.Pool
	queries  *sqlc.Queries
	settings *settings.Store
}

// NewStore returns a catalog store backed by pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, queries: sqlc.New(pool), settings: settings.NewStore(pool)}
}

func (s *Store) getAddDefaults(ctx context.Context) (configured, effective AddDefaults, err error) {
	configured, err = addDefaultsKey.Get(ctx, s.settings)
	if err != nil {
		return AddDefaults{}, AddDefaults{}, err
	}
	defaults := configured
	movie, err := s.queries.ResolveDefaultIDs(ctx, sqlc.ResolveDefaultIDsParams{
		Kind: sqlc.MediaKindMovie, RootFolderID: defaults.Movie.RootFolderID, QualityProfileID: defaults.Movie.QualityProfileID,
	})
	if err != nil {
		return AddDefaults{}, AddDefaults{}, fmt.Errorf("resolve movie default IDs: %w", err)
	}
	series, err := s.queries.ResolveDefaultIDs(ctx, sqlc.ResolveDefaultIDsParams{
		Kind: sqlc.MediaKindSeries, RootFolderID: defaults.Series.RootFolderID, QualityProfileID: defaults.Series.QualityProfileID,
	})
	if err != nil {
		return AddDefaults{}, AddDefaults{}, fmt.Errorf("resolve series default IDs: %w", err)
	}
	defaults.Movie.RootFolderID = movie.RootFolderID
	defaults.Movie.QualityProfileID = movie.QualityProfileID
	defaults.Series.RootFolderID = series.RootFolderID
	defaults.Series.QualityProfileID = series.QualityProfileID
	if defaults.Movie.MinimumAvailability == "" {
		defaults.Movie.MinimumAvailability = AvailabilityReleased
	}
	if defaults.Series.SeasonFolder == nil {
		seasonFolder := true
		defaults.Series.SeasonFolder = &seasonFolder
	}
	return configured, defaults, nil
}

func (s *Store) setAddDefaults(ctx context.Context, defaults AddDefaults) error {
	return addDefaultsKey.Set(ctx, s.settings, defaults)
}

func (s *Store) insertRootFolder(ctx context.Context, kind MediaKind, path string) (RootFolder, error) {
	id, err := s.queries.InsertRootFolder(ctx, sqlc.InsertRootFolderParams{MediaKind: sqlc.MediaKind(kind), Path: path})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "root_folders_path_key" {
			return RootFolder{}, fmt.Errorf("%w: root %q", ErrAlreadyExists, path)
		}
		return RootFolder{}, fmt.Errorf("insert root folder: %w", err)
	}
	return RootFolder{ID: id, Kind: kind, Path: path}, nil
}

func (s *Store) listRootPaths(ctx context.Context) ([]string, error) {
	paths, err := s.queries.ListRootPaths(ctx)
	if err != nil {
		return nil, fmt.Errorf("list root paths: %w", err)
	}
	return paths, nil
}

func (s *Store) listRootFolders(ctx context.Context) ([]RootFolder, error) {
	return s.rootFoldersWithCounts(ctx, nil)
}

func (s *Store) readRootFolderWithCount(ctx context.Context, id int32) (RootFolder, error) {
	roots, err := s.rootFoldersWithCounts(ctx, &id)
	if err != nil {
		return RootFolder{}, err
	}
	if len(roots) == 0 {
		return RootFolder{}, fmt.Errorf("%w: root %d", ErrNotFound, id)
	}
	return roots[0], nil
}

func (s *Store) rootFoldersWithCounts(ctx context.Context, id *int32) ([]RootFolder, error) {
	rows, err := s.queries.ListRootFolders(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list root folders: %w", err)
	}
	roots := make([]RootFolder, 0, len(rows))
	for _, row := range rows {
		roots = append(roots, RootFolder{ID: row.ID, Kind: MediaKind(row.MediaKind), Path: row.Path, TitleCount: row.TitleCount})
	}
	return roots, nil
}

func (s *Store) withTx(ctx context.Context, action func(*sqlc.Queries) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return action(s.queries.WithTx(tx)) })
}

func (s *Store) supportedLanguage(ctx context.Context, code string) (bool, error) {
	supported, err := s.queries.SupportedLanguage(ctx, code)
	if err != nil {
		return false, fmt.Errorf("check catalog language: %w", err)
	}
	return supported, nil
}

func (s *Store) titleIDs(ctx context.Context, kind MediaKind, ids []int32) (map[int]int32, error) {
	rows, err := s.queries.TitleIDs(ctx, sqlc.TitleIDsParams{Kind: sqlc.MediaKind(kind), TmdbIds: ids})
	if err != nil {
		return nil, fmt.Errorf("find catalog IDs: %w", err)
	}
	result := make(map[int]int32, len(rows))
	for _, row := range rows {
		result[int(row.TmdbID)] = row.ID
	}
	return result, nil
}

// insertMovie stores a prepared title and its alternate titles together.
func (s *Store) insertMovie(ctx context.Context, movie preparedMovie, path string, defaults MovieDefaults, now time.Time) (int32, error) {
	rating, votes := tmdbRating(movie.TitleMetadata)
	var id int32
	err := s.withTx(ctx, func(queries *sqlc.Queries) error {
		var err error
		id, err = queries.InsertMovie(ctx, sqlc.InsertMovieParams{
			TmdbID: movie.TMDBID, ImdbID: optionalString(movie.IMDbID), Title: movie.Title, CleanTitle: cleanTitle(MediaMovie, movie.Title),
			Year: optionalNumber(movie.Year), Overview: movie.Overview, PosterPath: optionalString(movie.PosterPath), RuntimeMinutes: optionalNumber(movie.RuntimeMinutes),
			OriginalLanguage: sqlc.Language(movie.OriginalLanguage), InCinemasOn: dbDate(movie.InCinemasOn), DigitalReleaseOn: dbDate(movie.DigitalReleaseOn),
			PhysicalReleaseOn: dbDate(movie.PhysicalReleaseOn), Path: path, MinimumAvailability: sqlc.MinimumAvailability(defaults.MinimumAvailability), QualityProfileID: defaults.QualityProfileID,
			AddedAt: pgtype.Timestamptz{Time: now, Valid: true}, TmdbRating: rating, TmdbVotes: votes,
			MetadataLanguage: sqlc.Language(movie.MetadataLanguage),
		})
		if err != nil {
			return err
		}
		return storeLocalizedMetadata(ctx, queries, MediaMovie, id, movie.TitleMetadata)
	})
	if err != nil {
		return 0, fmt.Errorf("insert movie: %w", err)
	}
	return id, nil
}

// ErrTVDBIDInUse means another series already holds the supplied TVDB ID.
var ErrTVDBIDInUse = errors.New("TVDB id already belongs to a series")

type tvdbIDInUseError struct{ id int32 }

func (e tvdbIDInUseError) Error() string { return fmt.Sprintf("%s: %d", ErrTVDBIDInUse, e.id) }
func (e tvdbIDInUseError) Unwrap() error { return ErrTVDBIDInUse }

// insertSeries atomically stores a prepared title, its alternate titles, seasons and episodes.
func (s *Store) insertSeries(ctx context.Context, series preparedSeries, path string, defaults SeriesDefaults, selected []int, now time.Time) (int32, error) {
	selection, err := series.seasonSelection(selected)
	if err != nil {
		return 0, err
	}
	rating, votes := tmdbRating(series.TitleMetadata)
	var id int32
	err = s.withTx(ctx, func(queries *sqlc.Queries) error {
		var err error
		id, err = queries.InsertSeries(ctx, sqlc.InsertSeriesParams{
			TmdbID: series.TMDBID, TvdbID: series.TVDBID, ImdbID: optionalString(series.IMDbID), Title: series.Title, CleanTitle: cleanTitle(MediaSeries, series.Title),
			Year: optionalNumber(series.Year), Overview: series.Overview, PosterPath: optionalString(series.PosterPath), RuntimeMinutes: optionalNumber(series.RuntimeMinutes),
			OriginalLanguage: sqlc.Language(series.OriginalLanguage), Status: sqlc.SeriesStatus(series.Status), SeriesType: sqlc.SeriesType(series.SeriesType),
			Path: path, SeasonFolder: defaults.SeasonFolder == nil || *defaults.SeasonFolder, QualityProfileID: defaults.QualityProfileID,
			AddedAt: pgtype.Timestamptz{Time: now, Valid: true}, TmdbRating: rating, TmdbVotes: votes,
			MetadataLanguage: sqlc.Language(series.MetadataLanguage),
		})
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "series_tvdb_id_key" {
				return tvdbIDInUseError{id: series.TVDBID}
			}
			return err
		}
		if err := storeLocalizedMetadata(ctx, queries, MediaSeries, id, series.TitleMetadata); err != nil {
			return err
		}
		for _, season := range series.Seasons {
			if err := queries.InsertSeason(ctx, sqlc.InsertSeasonParams{SeriesID: id, SeasonNumber: season, Selected: selection[season]}); err != nil {
				return err
			}
		}
		for _, episode := range series.Episodes {
			if err := insertEpisode(ctx, queries, id, episode); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("insert series: %w", err)
	}
	return id, nil
}

func (series preparedSeries) seasonSelection(selected []int) (map[int32]bool, error) {
	result := make(map[int32]bool, len(selected))
	for _, value := range selected {
		number, ok := catalogNumber(value)
		if !ok || !slices.Contains(series.Seasons, number) {
			return nil, fmt.Errorf("%w: season %d", ErrNotFound, value)
		}
		result[number] = true
	}
	return result, nil
}

func storeLocalizedMetadata(ctx context.Context, queries *sqlc.Queries, kind MediaKind, id int32, metadata TitleMetadata) error {
	if err := replaceAlternateTitles(ctx, queries, kind, id, metadata.AlternateTitles); err != nil {
		return err
	}
	var locales, overviews [len(overviewLocales)]string
	for i, locale := range overviewLocales {
		locales[i], overviews[i] = locale.code, metadata.Overviews[locale.code]
	}
	if kind == MediaMovie {
		return queries.UpsertMovieOverviews(ctx, sqlc.UpsertMovieOverviewsParams{ID: id, Locales: locales[:], Overviews: overviews[:]})
	}
	return queries.UpsertSeriesOverviews(ctx, sqlc.UpsertSeriesOverviewsParams{ID: id, Locales: locales[:], Overviews: overviews[:]})
}

func replaceAlternateTitles(ctx context.Context, queries *sqlc.Queries, kind MediaKind, id int32, titles []string) error {
	normalized := make([]string, 0, len(titles))
	originals := make([]string, 0, len(titles))
	seen := make(map[string]bool, len(titles))
	for _, title := range titles {
		clean := cleanTitle(kind, title)
		if clean == "" || seen[clean] {
			continue
		}
		seen[clean] = true
		normalized, originals = append(normalized, clean), append(originals, title)
	}
	if kind == MediaMovie {
		return queries.ReplaceMovieAlternateTitles(ctx, sqlc.ReplaceMovieAlternateTitlesParams{ID: id, CleanTitles: normalized, Titles: originals})
	}
	return queries.ReplaceSeriesAlternateTitles(ctx, sqlc.ReplaceSeriesAlternateTitlesParams{ID: id, CleanTitles: normalized, Titles: originals})
}

func insertEpisode(ctx context.Context, queries *sqlc.Queries, seriesID int32, episode preparedEpisode) error {
	return queries.InsertEpisode(ctx, sqlc.InsertEpisodeParams{
		SeriesID: seriesID, TvdbID: episode.TVDBID,
		SeasonNumber: episode.Position.season, EpisodeNumber: episode.Position.number, AbsoluteNumber: episode.AbsoluteNumber,
		RuntimeMinutes: episode.RuntimeMinutes, Title: episode.Title, Overview: episode.Overview, AiredAt: dbTimestamp(episode.AiredAt),
	})
}

func dbDate(date *time.Time) pgtype.Date {
	if date == nil {
		return pgtype.Date{}
	}
	return pgtype.Date{Time: *date, Valid: true}
}

func dbTimestamp(date *time.Time) pgtype.Timestamptz {
	if date == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *date, Valid: true}
}

func (s *Store) listRefreshTitles(ctx context.Context) ([]refreshTitleID, error) {
	rows, err := s.queries.ListRefreshTitles(ctx)
	if err != nil {
		return nil, fmt.Errorf("list titles for refresh: %w", err)
	}
	titles := make([]refreshTitleID, 0, len(rows))
	for _, row := range rows {
		titles = append(titles, refreshTitleID{kind: MediaKind(row.Kind), id: row.ID})
	}
	return titles, nil
}

func (s *Store) refreshState(ctx context.Context, title refreshTitleID, now time.Time) (refreshState, error) {
	var state refreshState
	var err error
	switch title.kind {
	case MediaMovie:
		var row sqlc.ReadMovieForRefreshRow
		row, err = s.queries.ReadMovieForRefresh(ctx, title.id)
		state = refreshState{
			tmdbID: int(row.TmdbID), refreshedAt: nullableTime(row.RefreshedAt.Time, row.RefreshedAt.Valid), missingOverviews: row.MissingOverviews,
			digital: nullableTime(row.DigitalReleaseOn.Time, row.DigitalReleaseOn.Valid), physical: nullableTime(row.PhysicalReleaseOn.Time, row.PhysicalReleaseOn.Valid),
			originalLanguage: string(row.OriginalLanguage), metadataLanguage: string(row.MetadataLanguage), languageOverride: languageCode(row.OriginalLanguageOverride),
		}
	case MediaSeries:
		var row sqlc.ReadSeriesForRefreshRow
		row, err = s.queries.ReadSeriesForRefresh(ctx, sqlc.ReadSeriesForRefreshParams{ID: title.id, AsOf: dbTimestamp(&now)})
		state = refreshState{
			tmdbID: int(row.TmdbID), tvdbID: int(row.TvdbID), refreshedAt: nullableTime(row.RefreshedAt.Time, row.RefreshedAt.Valid), missingOverviews: row.MissingOverviews,
			status: SeriesStatus(row.Status), lastAiredAt: nullableTime(row.LastAiredAt.Time, row.LastAiredAt.Valid),
			originalLanguage: string(row.OriginalLanguage), metadataLanguage: string(row.MetadataLanguage), languageOverride: languageCode(row.OriginalLanguageOverride),
		}
	default:
		return refreshState{}, fmt.Errorf("%w: unknown media kind %q", ErrInvalidArgument, title.kind)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return refreshState{}, fmt.Errorf("%w: %s", ErrNotFound, title.scope())
	}
	if err != nil {
		return refreshState{}, fmt.Errorf("read %s for refresh: %w", title.scope(), err)
	}
	return state, nil
}

func languageCode(language *sqlc.Language) string {
	if language == nil {
		return ""
	}
	return string(*language)
}

func nullableTime(value time.Time, present bool) *time.Time {
	if !present {
		return nil
	}
	return &value
}

func (s *Store) refreshMovie(ctx context.Context, id int32, movie preparedMovie, now time.Time) error {
	rating, votes := tmdbRating(movie.TitleMetadata)
	err := s.withTx(ctx, func(queries *sqlc.Queries) error {
		if err := queries.UpdateMovieMetadata(ctx, sqlc.UpdateMovieMetadataParams{
			ID: id, ImdbID: optionalString(movie.IMDbID), Title: movie.Title, CleanTitle: cleanTitle(MediaMovie, movie.Title),
			Year: optionalNumber(movie.Year), Overview: movie.Overview, PosterPath: optionalString(movie.PosterPath), RuntimeMinutes: optionalNumber(movie.RuntimeMinutes),
			OriginalLanguage: sqlc.Language(movie.OriginalLanguage), InCinemasOn: dbDate(movie.InCinemasOn), DigitalReleaseOn: dbDate(movie.DigitalReleaseOn),
			PhysicalReleaseOn: dbDate(movie.PhysicalReleaseOn), RefreshedAt: pgtype.Timestamptz{Time: now, Valid: true},
			TmdbRating: rating, TmdbVotes: votes, MetadataLanguage: sqlc.Language(movie.MetadataLanguage),
		}); err != nil {
			return err
		}
		return storeLocalizedMetadata(ctx, queries, MediaMovie, id, movie.TitleMetadata)
	})
	if err != nil {
		return fmt.Errorf("update movie metadata: %w", err)
	}
	return nil
}

func (s *Store) refreshSeries(ctx context.Context, id int32, series preparedSeries, now time.Time) error {
	rating, votes := tmdbRating(series.TitleMetadata)
	err := s.withTx(ctx, func(queries *sqlc.Queries) error {
		if err := discoverSeasons(ctx, queries, id, series.Seasons); err != nil {
			return err
		}
		if err := reconcileEpisodes(ctx, queries, id, series.Episodes); err != nil {
			return err
		}
		if err := queries.DeleteUnlistedEmptySeasons(ctx, sqlc.DeleteUnlistedEmptySeasonsParams{SeriesID: id, SeasonNumbers: append([]int32{}, series.Seasons...)}); err != nil {
			return err
		}
		if err := queries.UpdateSeriesMetadata(ctx, sqlc.UpdateSeriesMetadataParams{
			ID: id, ImdbID: optionalString(series.IMDbID), Title: series.Title, CleanTitle: cleanTitle(MediaSeries, series.Title),
			Year: optionalNumber(series.Year), Overview: series.Overview, PosterPath: optionalString(series.PosterPath), RuntimeMinutes: optionalNumber(series.RuntimeMinutes),
			OriginalLanguage: sqlc.Language(series.OriginalLanguage), Status: sqlc.SeriesStatus(series.Status), RefreshedAt: pgtype.Timestamptz{Time: now, Valid: true},
			TmdbRating: rating, TmdbVotes: votes, MetadataLanguage: sqlc.Language(series.MetadataLanguage),
		}); err != nil {
			return err
		}
		return storeLocalizedMetadata(ctx, queries, MediaSeries, id, series.TitleMetadata)
	})
	if err != nil {
		return fmt.Errorf("update series metadata: %w", err)
	}
	return nil
}

func discoverSeasons(ctx context.Context, queries *sqlc.Queries, id int32, incoming []int32) error {
	current, err := queries.ListSeriesSeasons(ctx, id)
	if err != nil {
		return err
	}
	exists := make(map[int32]bool, len(current))
	var highest int32
	var follow bool
	for _, season := range current {
		exists[season.SeasonNumber] = true
		if season.SeasonNumber > highest {
			highest, follow = season.SeasonNumber, season.Selected
		}
	}
	for _, number := range incoming {
		if exists[number] {
			continue
		}
		if err := queries.InsertSeason(ctx, sqlc.InsertSeasonParams{SeriesID: id, SeasonNumber: number, Selected: follow && number > highest}); err != nil {
			return err
		}
	}
	return nil
}

func reconcileEpisodes(ctx context.Context, queries *sqlc.Queries, seriesID int32, incoming []preparedEpisode) error {
	current, err := queries.ListEpisodesForRefresh(ctx, seriesID)
	if err != nil {
		return err
	}
	byPosition := make(map[episodePosition]int32, len(incoming))
	byTVDB := make(map[int32]preparedEpisode, len(incoming))
	for _, episode := range incoming {
		byPosition[episode.Position] = episode.TVDBID
		byTVDB[episode.TVDBID] = episode
	}
	ids := make(map[int32]int32, len(current))
	occupied := make(map[episodePosition]bool, len(current))
	var obsolete []int32
	for _, episode := range current {
		currentPosition := episodePosition{episode.SeasonNumber, episode.EpisodeNumber}
		occupied[currentPosition] = true
		ids[episode.TvdbID] = episode.ID
		if _, retained := byTVDB[episode.TvdbID]; retained {
			continue
		}
		if episode.MediaFileID == nil {
			obsolete = append(obsolete, episode.ID)
		} else if replacement, conflicts := byPosition[currentPosition]; conflicts {
			return &EpisodeNumberConflict{SeasonNumber: episode.SeasonNumber, EpisodeNumber: episode.EpisodeNumber, RetainedTVDBID: episode.TvdbID, IncomingTVDBID: replacement}
		}
	}
	if len(obsolete) > 0 {
		if err := queries.DeleteEpisodes(ctx, obsolete); err != nil {
			return err
		}
	}
	// Free the old numbers before placing any moves, including swaps across seasons. TVDB's
	// positions are non-negative; reserve unused negative numbers, in the original seasons.
	// The reservations only live inside this transaction and never appear in a catalog read.
	scratch := int64(-1)
	for _, episode := range current {
		next, ok := byTVDB[episode.TvdbID]
		if !ok || next.Position == (episodePosition{episode.SeasonNumber, episode.EpisodeNumber}) {
			continue
		}
		for scratch >= math.MinInt32 && occupied[episodePosition{episode.SeasonNumber, int32(scratch)}] {
			scratch--
		}
		if scratch < math.MinInt32 {
			return errors.New("no temporary episode number available")
		}
		if err := queries.ReserveEpisodeNumber(ctx, sqlc.ReserveEpisodeNumberParams{ID: episode.ID, EpisodeNumber: int32(scratch)}); err != nil {
			return err
		}
		scratch--
	}
	for _, episode := range incoming {
		id, exists := ids[episode.TVDBID]
		if !exists {
			if err := insertEpisode(ctx, queries, seriesID, episode); err != nil {
				return err
			}
			continue
		}
		if err := queries.UpdateEpisodeMetadata(ctx, sqlc.UpdateEpisodeMetadataParams{
			ID: id, SeasonNumber: episode.Position.season, EpisodeNumber: episode.Position.number,
			AbsoluteNumber: episode.AbsoluteNumber, Title: episode.Title, Overview: episode.Overview, AiredAt: dbTimestamp(episode.AiredAt), RuntimeMinutes: episode.RuntimeMinutes,
		}); err != nil {
			return err
		}
	}
	return nil
}
