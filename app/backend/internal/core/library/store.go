package library

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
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
	queries  *sqlc.Queries
	settings *settings.Store
}

// NewStore returns a catalog store backed by pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{queries: sqlc.New(pool), settings: settings.NewStore(pool)}
}

func (s *Store) getAddDefaults(ctx context.Context) (AddDefaults, error) {
	defaults, err := addDefaultsKey.Get(ctx, s.settings)
	if err != nil {
		return AddDefaults{}, err
	}
	movie, err := s.queries.ResolveDefaultIDs(ctx, sqlc.ResolveDefaultIDsParams{
		Kind: sqlc.MediaKindMovie, RootFolderID: defaults.Movie.RootFolderID, QualityProfileID: defaults.Movie.QualityProfileID,
	})
	if err != nil {
		return AddDefaults{}, fmt.Errorf("resolve movie default IDs: %w", err)
	}
	series, err := s.queries.ResolveDefaultIDs(ctx, sqlc.ResolveDefaultIDsParams{
		Kind: sqlc.MediaKindSeries, RootFolderID: defaults.Series.RootFolderID, QualityProfileID: defaults.Series.QualityProfileID,
	})
	if err != nil {
		return AddDefaults{}, fmt.Errorf("resolve series default IDs: %w", err)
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
	return defaults, nil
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
	rows, err := s.queries.ListRootFolders(ctx)
	if err != nil {
		return nil, fmt.Errorf("list root folders: %w", err)
	}
	roots := make([]RootFolder, 0, len(rows))
	for _, row := range rows {
		roots = append(roots, RootFolder{ID: row.ID, Kind: MediaKind(row.MediaKind), Path: row.Path, TitleCount: row.TitleCount})
	}
	return roots, nil
}
