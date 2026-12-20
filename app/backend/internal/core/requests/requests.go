// Package requests owns title discovery, search, and media request decisions.
package requests

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/requests/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/users"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tmdb"
)

// Adder adds a title or selects additional seasons in the library.
type Adder interface {
	Add(context.Context, library.AddRequest) (int32, error)
}

// PlexURL returns the Plex page of a catalog title, or "" when Plex holds none.
type PlexURL func(ctx context.Context, kind library.MediaKind, id int32) (string, error)

// Requests implements the request and discovery domain.
type Requests struct {
	pool       *pgxpool.Pool
	queries    *sqlc.Queries
	settings   *settings.Store
	users      *users.Store
	catalog    *library.Library
	adder      Adder
	tmdb       *tmdb.Client
	episodes   library.EpisodeSource
	plexURL    PlexURL
	locks      titleLocks
	onApproved func(kind library.MediaKind, libraryID int32, seasons []int32)
}

// New builds the requests domain on the shared pool.
// When set, onApproved runs after the decision is committed and must not block. A nil plexURL links no title to Plex.
func New(pool *pgxpool.Pool, catalog *library.Library, adder Adder, client *tmdb.Client, episodes library.EpisodeSource, plexURL PlexURL, onApproved func(kind library.MediaKind, libraryID int32, seasons []int32)) *Requests {
	return &Requests{pool: pool, queries: sqlc.New(pool), settings: settings.NewStore(pool), users: users.New(pool), catalog: catalog, adder: adder, tmdb: client, episodes: episodes, plexURL: plexURL, onApproved: onApproved}
}

// Caller holds the verified login and whether the listener admitted them as an admin.
type Caller struct {
	Login string
	Admin bool
}

func (caller Caller) identity() (email, login *string) {
	if email := users.EmailForLogin(caller.Login, !caller.Admin); email != "" {
		return &email, nil
	}
	return nil, &caller.Login
}

// TitleKey identifies a TMDB movie or series.
type TitleKey struct {
	Kind   library.MediaKind
	TMDBID int32
}

func (key TitleKey) validate() error {
	if key.Kind != library.MediaMovie && key.Kind != library.MediaSeries {
		return fmt.Errorf("%w: expected movie or series", library.ErrInvalidArgument)
	}
	if key.TMDBID <= 0 {
		return fmt.Errorf("%w: TMDB title %d", library.ErrNotFound, key.TMDBID)
	}
	return nil
}

// Placement contains the optional overrides for a new title.
type Placement struct {
	RootFolderID     int32
	QualityProfileID int32
}

// RequestPlacement returns a catalog ID or the effective placement for adding the title.
func (r *Requests) RequestPlacement(ctx context.Context, key TitleKey) (int32, Placement, error) {
	if err := key.validate(); err != nil {
		return 0, Placement{}, err
	}
	ids, err := r.catalog.CatalogTitleIDs(ctx, key.Kind, []int32{key.TMDBID})
	if id := ids[int(key.TMDBID)]; err != nil || id != 0 {
		return id, Placement{}, err
	}
	placement, err := r.placementDefaults(ctx, key.Kind)
	return 0, placement, err
}

func (r *Requests) placementDefaults(ctx context.Context, kind library.MediaKind) (Placement, error) {
	_, defaults, err := r.catalog.GetAddDefaults(ctx)
	if kind == library.MediaMovie {
		return Placement{RootFolderID: defaults.Movie.RootFolderID, QualityProfileID: defaults.Movie.QualityProfileID}, err
	}
	return Placement{RootFolderID: defaults.Series.RootFolderID, QualityProfileID: defaults.Series.QualityProfileID}, err
}

// Defaults governs the auto-approval preference of new accounts.
type Defaults struct {
	AutoApprove bool `json:"auto_approve"`
}

var defaultsKey = settings.JSON[Defaults]("requests.defaults")

// Defaults returns the current default, which is off when unset.
func (r *Requests) Defaults(ctx context.Context) (Defaults, error) {
	return defaultsKey.Get(ctx, r.settings)
}

// UpdateDefaults saves the default for future accounts.
func (r *Requests) UpdateDefaults(ctx context.Context, defaults Defaults) error {
	return defaultsKey.Set(ctx, r.settings, defaults)
}

// ListUsers returns the request accounts and their counts.
func (r *Requests) ListUsers(ctx context.Context) ([]users.User, error) { return r.users.List(ctx) }

// UpdateUser sets the user's preference for future requests.
func (r *Requests) UpdateUser(ctx context.Context, id int32, autoApprove bool) error {
	return r.users.SetAutoApprove(ctx, id, autoApprove)
}

// Status describes the decision on a request.
type Status string

// Request decision states.
const (
	Pending  Status = "pending"
	Approved Status = "approved"
	Declined Status = "declined"
)

// Item is a stored request with current title information.
type Item struct {
	Title       Poster
	ID          int32
	Seasons     []int32
	Status      Status
	RequestedAt time.Time
	DecidedAt   *time.Time
	Requester   string
	DecidedBy   string
}

func storedItem(row sqlc.MediaRequest, seasons []int32) Item {
	item := Item{ID: row.ID, Title: Poster{Key: requestKey(row)}, Seasons: seasons, Status: Status(row.Status), RequestedAt: row.RequestedAt.Time}
	if row.DecidedAt.Valid {
		item.DecidedAt = &row.DecidedAt.Time
	}
	if row.DecidedBy != nil {
		item.DecidedBy = *row.DecidedBy
	}
	return item
}

func requestKey(row sqlc.MediaRequest) TitleKey {
	return TitleKey{Kind: library.MediaKind(row.MediaKind), TMDBID: row.TmdbID}
}

func requestError(id int32, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: request %d", library.ErrNotFound, id)
	}
	return err
}

func tmdbError(err error, notFound bool) error {
	if notFound && errors.Is(err, tmdb.ErrNotFound) {
		return fmt.Errorf("%w: %w", library.ErrNotFound, err)
	}
	return &library.MetadataError{Provider: "tmdb", Err: err}
}
