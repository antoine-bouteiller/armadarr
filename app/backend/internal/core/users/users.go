// Package users owns requester accounts and their auto-approval preference.
package users

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/users/internal/sqlc"
)

// ErrNotFound indicates that no user has the requested ID.
var ErrNotFound = errors.New("user not found")

// User is an account and its request count.
type User struct {
	ID           int32
	Email        string
	CreatedAt    time.Time
	AutoApprove  bool
	RequestCount int32
}

// EmailForLogin returns the account email, or an empty string for a non-email private login.
func EmailForLogin(login string, public bool) string {
	separator := strings.LastIndexByte(login, '@')
	if public || (separator >= 0 && strings.Contains(login[separator+1:], ".")) {
		return strings.ToLower(login)
	}
	return ""
}

// Store reads and writes accounts.
type Store struct{ queries *sqlc.Queries }

// New returns an account store backed by PostgreSQL.
func New(pool *pgxpool.Pool) *Store { return &Store{queries: sqlc.New(pool)} }

// WithTx keeps account creation atomic with the feature that first meets the user.
func (s *Store) WithTx(tx pgx.Tx) *Store { return &Store{queries: s.queries.WithTx(tx)} }

// Locale reads the stored choice without creating an account. An empty result follows the browser.
func (s *Store) Locale(ctx context.Context, email string) (string, error) {
	user, err := s.queries.FindUser(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if user.Locale == nil {
		return "", err
	}
	return string(*user.Locale), err
}

// UpdateLocale stores the choice, creating the account if this is its first use.
func (s *Store) UpdateLocale(ctx context.Context, email, locale string, defaultAutoApprove func() (bool, error)) error {
	id, _, err := s.Ensure(ctx, email, defaultAutoApprove)
	if err != nil {
		return err
	}
	var choice *sqlc.InterfaceLocale
	if locale != "" {
		choice = new(sqlc.InterfaceLocale(locale))
	}
	return s.queries.SetLocale(ctx, sqlc.SetLocaleParams{ID: id, Locale: choice})
}

// AutoApprove reads the account preference or the default without creating an account.
func (s *Store) AutoApprove(ctx context.Context, email string, defaultAutoApprove func() (bool, error)) (bool, error) {
	user, err := s.queries.FindUser(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return defaultAutoApprove()
	}
	return user.AutoApprove, err
}

// Ensure reads an account or creates it using the current default, without overriding a concurrent insert.
func (s *Store) Ensure(ctx context.Context, email string, defaultAutoApprove func() (bool, error)) (id int32, autoApprove bool, err error) {
	user, err := s.queries.FindUser(ctx, email)
	if !errors.Is(err, pgx.ErrNoRows) {
		return user.ID, user.AutoApprove, err
	}
	preferred, err := defaultAutoApprove()
	if err != nil {
		return 0, false, err
	}
	inserted, err := s.queries.InsertUser(ctx, sqlc.InsertUserParams{Email: email, AutoApprove: preferred})
	if !errors.Is(err, pgx.ErrNoRows) {
		return inserted.ID, inserted.AutoApprove, err
	}
	user, err = s.queries.FindUser(ctx, email)
	return user.ID, user.AutoApprove, err
}

// List returns accounts with their current preferences and request counts.
func (s *Store) List(ctx context.Context) ([]User, error) {
	rows, err := s.queries.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]User, 0, len(rows))
	for _, row := range rows {
		result = append(result, User{ID: row.ID, Email: row.Email, CreatedAt: row.CreatedAt.Time, AutoApprove: row.AutoApprove, RequestCount: row.RequestCount})
	}
	return result, nil
}

// SetAutoApprove changes only the preference for later requests.
func (s *Store) SetAutoApprove(ctx context.Context, id int32, enabled bool) error {
	changed, err := s.queries.SetAutoApprove(ctx, sqlc.SetAutoApproveParams{ID: id, AutoApprove: enabled})
	if err != nil {
		return err
	}
	if changed == 0 {
		return fmt.Errorf("%w: %d", ErrNotFound, id)
	}
	return nil
}
