package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/providers/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

// Config is the public portion of a saved account.
type Config struct {
	ID             int32
	Kind           Kind
	Name           string
	Enabled        bool
	Settings       Settings
	HasCredentials bool
	Username       string
	BackoffUntil   time.Time
	QuotaUntil     time.Time
}

// Settings contains the non-secret provider options.
type Settings struct {
	UseHash bool `json:"use_hash,omitempty"`
}

// Credentials are OpenSubtitles.com credentials. Only the username is ever read back.
// An anonymous account has an API key without a username or password.
type Credentials struct {
	APIKey   string `json:"api_key"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// Change replaces only supplied fields. Clearing credentials also disables the account.
type Change struct {
	Enabled          *bool
	Settings         *Settings
	Credentials      *Credentials
	ClearCredentials bool
}

var (
	// ErrNotFound is returned for an unknown account.
	ErrNotFound = errors.New("subtitle provider not found")
	// ErrInvalid is returned for invalid account input.
	ErrInvalid = errors.New("invalid subtitle provider configuration")
	// ErrPrecondition is returned when enabling or testing OpenSubtitles.com without credentials.
	ErrPrecondition = errors.New("OpenSubtitles.com requires saved credentials")
	// ErrStorage distinguishes local persistence failures from provider outcomes.
	ErrStorage = errors.New("subtitle provider storage failure")
)

// Store persists subtitle provider configuration and call history in PostgreSQL.
type Store struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
	cipher  *secrets.Cipher
}

// NewStore uses cipher to seal credentials bound to their configured account ID.
func NewStore(pool *pgxpool.Pool, cipher *secrets.Cipher) *Store {
	return &Store{pool: pool, queries: sqlc.New(pool), cipher: cipher}
}

type account struct {
	Config
	rawSettings string
	sealed      *string
}

func decodeAccount(row sqlc.SubtitleProvider) account {
	kind := Kind(row.Kind)
	// An invalid row remains listable and repairable; opening it reports misconfiguration.
	settings, _ := decodeSettings(kind, row.Settings)
	return account{
		Config: Config{
			ID: row.ID, Kind: kind, Name: row.Name, Enabled: row.Enabled,
			Settings: settings, HasCredentials: row.Secrets != nil,
		},
		rawSettings: row.Settings, sealed: row.Secrets,
	}
}

func decodeSettings(kind Kind, raw string) (Settings, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &fields) != nil || fields == nil {
		return Settings{}, false
	}
	if len(fields) == 0 {
		return Settings{}, true
	}
	var useHash *bool
	if kind != OpenSubtitlesCom || len(fields) != 1 || json.Unmarshal(fields["use_hash"], &useHash) != nil || useHash == nil {
		return Settings{}, false
	}
	return Settings{UseHash: *useHash}, true
}

func (s *Store) list(ctx context.Context) ([]Config, error) {
	rows, err := s.queries.ListAccounts(ctx)
	if err != nil {
		return nil, storageError(ctx, "list accounts", err)
	}
	var accounts []Config
	for _, row := range rows {
		kind := Kind(row.Kind)
		settings, _ := decodeSettings(kind, row.Settings)
		accounts = append(accounts, Config{
			ID: row.ID, Kind: kind, Name: row.Name, Enabled: row.Enabled,
			Settings: settings, HasCredentials: row.Secrets != nil, Username: s.username(row.ID, row.Secrets),
		})
	}
	return accounts, nil
}

func (s *Store) get(ctx context.Context, id int32) (account, error) {
	row, err := s.queries.GetAccount(ctx, id)
	return decodeAccount(row), storageError(ctx, "get account", err)
}

func (s *Store) update(ctx context.Context, id int32, change Change) (Config, error) {
	var saved account
	err := pgx.BeginFunc(ctx, s.pool, func(transaction pgx.Tx) error {
		queries := s.queries.WithTx(transaction)
		current, err := queries.LockAccount(ctx, id)
		if err != nil {
			return err
		}
		saved = decodeAccount(current)
		if err := saved.apply(change); err != nil {
			return err
		}
		if change.ClearCredentials {
			saved.sealed = nil
		} else if change.Credentials != nil {
			saved.sealed = new(s.seal(id, change.Credentials))
		}
		saved.Username = s.username(id, saved.sealed)
		return queries.UpdateAccount(ctx, sqlc.UpdateAccountParams{
			ID: id, Enabled: saved.Enabled, Settings: saved.rawSettings, Secrets: saved.sealed,
		})
	})
	if err != nil {
		return Config{}, storageError(ctx, "update account", err)
	}
	return saved.Config, nil
}

func (a *account) apply(change Change) error {
	if change.Enabled != nil {
		a.Enabled = *change.Enabled
	}
	if change.Settings != nil {
		if a.Kind != OpenSubtitlesCom {
			return fmt.Errorf("%w: settings do not match subtitle provider kind", ErrInvalid)
		}
		a.Settings = *change.Settings
		encoded, _ := json.Marshal(a.Settings)
		a.rawSettings = string(encoded)
	}
	if (change.Credentials != nil || change.ClearCredentials) && a.Kind != OpenSubtitlesCom {
		return fmt.Errorf("%w: credentials are for OpenSubtitles.com only", ErrInvalid)
	}
	if creds := change.Credentials; creds != nil {
		anonymous := strings.TrimSpace(creds.Username) == "" && strings.TrimSpace(creds.Password) == ""
		if change.ClearCredentials || strings.TrimSpace(creds.APIKey) == "" ||
			(!anonymous && (strings.TrimSpace(creds.Username) == "" || strings.TrimSpace(creds.Password) == "")) {
			return fmt.Errorf("%w: supply an API key with both or neither of username and password, or clear them", ErrInvalid)
		}
		a.HasCredentials = true
	}
	if change.ClearCredentials {
		a.Enabled, a.HasCredentials = false, false
	}
	if a.Kind == OpenSubtitlesCom && a.Enabled && !a.HasCredentials {
		return ErrPrecondition
	}
	return nil
}

func secretsAAD(id int32) string { return "subtitle_providers.secrets:" + strconv.Itoa(int(id)) }

func (s *Store) seal(id int32, credentials *Credentials) string {
	sealed := *credentials
	if strings.TrimSpace(sealed.Username) == "" {
		sealed.Username, sealed.Password = "", ""
	}
	plaintext, _ := json.Marshal(sealed) //nolint:gosec // sealed immediately
	return s.cipher.Seal(plaintext, secretsAAD(id))
}

// username reads back the saved login, or "" when there is none or it no longer opens.
func (s *Store) username(id int32, sealed *string) string {
	if sealed == nil || s.cipher == nil {
		return ""
	}
	opened, err := s.cipher.Open(*sealed, secretsAAD(id))
	if err != nil {
		return ""
	}
	var credentials Credentials
	if json.Unmarshal(opened, &credentials) != nil {
		return ""
	}
	return credentials.Username
}

func storageError(ctx context.Context, operation string, err error) error {
	switch {
	case err == nil, errors.Is(err, ErrInvalid), errors.Is(err, ErrPrecondition):
		return err
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNotFound
	}
	// PostgreSQL diagnostics can include literal values; keep them out of errors and logs.
	return fmt.Errorf("%w: %s", ErrStorage, operation)
}
