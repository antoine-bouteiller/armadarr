package plex

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/plex/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

type (
	config       = settings.PlexLink
	serverConfig = settings.PlexServer
	userConfig   = settings.PlexUser
)

// Store commits applied state and issue changes under the selected target.
type Store struct {
	pool     *pgxpool.Pool
	cipher   *secrets.Cipher
	settings *settings.Store
	issues   *tasks.Reporter
}

func unreadable(err error) bool {
	return errors.Is(err, secrets.ErrUndecryptable) || errors.Is(err, settings.ErrInvalidPlexLink)
}

func (s *Store) load(ctx context.Context) (config, error) {
	link, err := s.settings.PlexLink(ctx, s.cipher)
	if unreadable(err) {
		// A lost encryption key must not prevent a fresh sign-in.
		return config{}, nil
	}
	return link, err
}

func (s *Store) save(ctx context.Context, next config) error {
	return pgx.BeginFunc(ctx, s.pool, func(transaction pgx.Tx) error {
		links := s.settings.WithTx(transaction)
		if err := links.LockPlexLink(ctx); err != nil {
			return err
		}
		current, err := links.PlexLink(ctx, s.cipher)
		if err != nil && !unreadable(err) {
			return err
		}
		changedServer := next.Server != nil && (current.Server == nil || current.Server.MachineIdentifier != next.Server.MachineIdentifier)
		reset := unreadable(err) || next.AccountToken == "" || changedServer
		queries := sqlc.New(transaction)
		if reset {
			if err := queries.ClearItems(ctx); err != nil {
				return err
			}
			if err := s.issues.ClearIn(ctx, transaction); err != nil {
				return err
			}
		}
		if reset || next.User != nil && current.User.UUID != next.User.UUID {
			if err := queries.ClearParts(ctx); err != nil {
				return err
			}
		}
		return links.SetPlexLink(ctx, s.cipher, next)
	})
}

var errSelectionChanged = errors.New("plex: selection changed")

func (s *Store) apply(ctx context.Context, started config, write func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(transaction pgx.Tx) error {
		links := s.settings.WithTx(transaction)
		if err := links.SharePlexLink(ctx); err != nil {
			return err
		}
		current, err := links.PlexLink(ctx, s.cipher)
		if err != nil {
			return err
		}
		if current.Server == nil || current.Server.MachineIdentifier != started.Server.MachineIdentifier || current.User.UUID != started.User.UUID {
			return errSelectionChanged
		}
		return write(transaction)
	})
}
