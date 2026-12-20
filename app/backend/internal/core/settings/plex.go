package settings

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

const plexAAD = "settings.value:plex.link"

// ErrInvalidPlexLink means the sealed document cannot supply a usable account.
var ErrInvalidPlexLink = errors.New("invalid Plex link")

// PlexLink is the sealed account setting. Server and User are present together.
type PlexLink struct {
	ClientIdentifier string      `json:"client_identifier"`
	AccountToken     string      `json:"account_token"`
	LinkedAt         time.Time   `json:"linked_at"`
	Server           *PlexServer `json:"server,omitempty"`
	User             *PlexUser   `json:"user,omitempty"`
}

// PlexServer holds the selected connection and owner credential.
type PlexServer struct {
	MachineIdentifier string `json:"machine_identifier"`
	Name              string `json:"name"`
	URL               string `json:"url"`
	Token             string `json:"token"`
}

// PlexUser has a separate stream credential only for a non-owner.
type PlexUser struct {
	UUID  string `json:"uuid"`
	Title string `json:"title"`
	Token string `json:"token"`
}

// PlexLink returns a zero link when the account is not connected.
func (s *Store) PlexLink(ctx context.Context, cipher *secrets.Cipher) (PlexLink, error) {
	raw, err := s.q.GetSetting(ctx, "plex.link")
	if errors.Is(err, pgx.ErrNoRows) {
		return PlexLink{}, nil
	}
	if err != nil {
		return PlexLink{}, err
	}
	plain, err := cipher.Open(raw, plexAAD)
	if err != nil {
		return PlexLink{}, err
	}
	var link PlexLink
	if err := json.Unmarshal(plain, &link); err != nil || link.AccountToken == "" || (link.Server == nil) != (link.User == nil) {
		return PlexLink{}, ErrInvalidPlexLink
	}
	return link, nil
}

// SetPlexLink seals the whole document or deletes a zero link.
func (s *Store) SetPlexLink(ctx context.Context, cipher *secrets.Cipher, link PlexLink) error {
	if link == (PlexLink{}) {
		return s.q.DeletePlexLink(ctx)
	}
	plain, err := json.Marshal(link)
	if err != nil {
		return err
	}
	return s.q.UpsertSetting(ctx, sqlc.UpsertSettingParams{Key: "plex.link", Value: cipher.Seal(plain, plexAAD)})
}

// LockPlexLink excludes run writes until the selection transaction ends.
func (s *Store) LockPlexLink(ctx context.Context) error { return s.q.LockPlexLink(ctx) }

// SharePlexLink keeps the selection stable while a run commits its result.
func (s *Store) SharePlexLink(ctx context.Context) error { return s.q.SharePlexLink(ctx) }
