package indexers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

// Config describes an indexer without exposing its credentials.
type Config struct {
	ID                       int32
	Kind                     Kind
	Name                     string
	Enabled, LastResort, RSS bool
	HasPasskey, HasAPIKey    bool
	Priority                 int32
	Settings                 json.RawMessage
	BackoffUntil             time.Time
	AdmittedMediaKinds       []MediaKind // populated by Indexers.List from registered driver metadata
}

// Change replaces only the supplied fields. Omitted credentials are retained.
type Change struct {
	Name                      *string
	Enabled, LastResort, RSS  *bool
	Settings                  json.RawMessage
	Passkey, APIKey           *string
	ClearPasskey, ClearAPIKey bool
}

var (
	// ErrNotFound reports an unknown indexer ID.
	ErrNotFound = errors.New("indexer not found")
	// ErrInvalid reports an invalid configuration or request.
	ErrInvalid = errors.New("invalid indexer configuration")
	// ErrNameTaken indicates that another configured source already uses the name.
	ErrNameTaken = fmt.Errorf("%w: indexer name is already in use", ErrInvalid)
	// ErrPrecondition reports a configuration state that prevents the requested operation.
	ErrPrecondition = errors.New("indexer precondition failed")
)

// Store persists indexer configurations and call history in PostgreSQL.
type Store struct {
	pool   *pgxpool.Pool
	q      *sqlc.Queries
	cipher *secrets.Cipher
}

// NewStore uses cipher to bind saved credentials to their indexer IDs.
func NewStore(pool *pgxpool.Pool, cipher *secrets.Cipher) *Store {
	return &Store{pool: pool, q: sqlc.New(pool), cipher: cipher}
}

// List returns configurations ordered by priority, then ID, without opening credentials.
func (s *Store) List(ctx context.Context) ([]Config, error) {
	rows, err := s.q.ListIndexers(ctx)
	if err != nil {
		return nil, storeError("list indexers", err)
	}
	configs := make([]Config, 0, len(rows))
	for _, row := range rows {
		configs = append(configs, configFromRow(sqlc.GetIndexerRow(row)))
	}
	slices.SortStableFunc(configs, func(a, b Config) int { return int(a.Priority - b.Priority) })
	return configs, nil
}

// Get returns one configuration without opening credentials.
func (s *Store) Get(ctx context.Context, id int32) (Config, error) {
	row, err := s.q.GetIndexer(ctx, id)
	if err != nil {
		return Config{}, storeError("get indexer", err)
	}
	return configFromRow(row), nil
}

func configFromRow(row sqlc.GetIndexerRow) Config {
	kind := Kind(row.Kind)
	return Config{
		ID: row.ID, Kind: kind, Name: row.Name, Enabled: row.Enabled, LastResort: row.LastResort, RSS: row.Rss,
		Settings: json.RawMessage(row.Settings), Priority: driverPriority(kind),
		HasPasskey: row.HasSecret && kind == YggReborn, HasAPIKey: row.HasSecret && kind == Torznab,
	}
}

func driverPriority(kind Kind) int32 {
	switch kind {
	case Knaben:
		return 10
	case Torznab:
		return 15
	case EZTV:
		return 20
	case Nyaa:
		return 25
	case LimeTorrents:
		return 30
	case YggReborn:
		return 50
	default:
		return 0
	}
}

func storeError(operation string, err error) error {
	if err == nil || errors.Is(err, ErrInvalid) || errors.Is(err, ErrPrecondition) {
		return err
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "indexers_name_key" {
		return ErrNameTaken
	}
	return fmt.Errorf("%s: %w", operation, err)
}
