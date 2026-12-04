// Package settings gives typed access to the settings table. Each key's owner defines its value
// shape and the only writer.
package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings/internal/sqlc"
)

// Store reads and writes settings through a pool or, after WithTx, a transaction.
type Store struct {
	q *sqlc.Queries
}

// NewStore returns a Store on pool.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{q: sqlc.New(pool)} }

// WithTx returns a Store whose reads and writes run in tx.
func (s *Store) WithTx(tx pgx.Tx) *Store { return &Store{q: s.q.WithTx(tx)} }

// Key is a setting whose value is a JSON document of type T.
type Key[T any] struct{ name string }

// JSON returns the Key of the setting_key value key.
func JSON[T any](key string) Key[T] { return Key[T]{name: key} }

// Get returns the stored value, or the zero T when the key was never set.
func (k Key[T]) Get(ctx context.Context, store *Store) (T, error) {
	var value T
	raw, err := store.q.GetSetting(ctx, k.name)
	if errors.Is(err, pgx.ErrNoRows) {
		return value, nil
	}
	if err != nil {
		return value, fmt.Errorf("read setting %s: %w", k.name, err)
	}
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		var zero T
		return zero, fmt.Errorf("decode setting %s: %w", k.name, err)
	}
	return value, nil
}

// Set stores value as the key's JSON document.
func (k Key[T]) Set(ctx context.Context, store *Store, value T) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode setting %s: %w", k.name, err)
	}
	if err := store.q.UpsertSetting(ctx, sqlc.UpsertSettingParams{Key: k.name, Value: string(raw)}); err != nil {
		return fmt.Errorf("write setting %s: %w", k.name, err)
	}
	return nil
}
