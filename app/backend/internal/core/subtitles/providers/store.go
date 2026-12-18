package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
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
	Priority       int32
	Settings       Settings
	HasCredentials bool
}

// Settings contains the non-secret provider options.
type Settings struct {
	UseHash bool `json:"use_hash,omitempty"`
}

// Credentials are write-only OpenSubtitles.com credentials.
type Credentials struct {
	APIKey   string `json:"api_key"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// Change replaces only supplied fields. A nil Credentials retains the saved value.
type Change struct {
	Name        *string
	Enabled     *bool
	Priority    *int32
	Settings    *Settings
	Credentials *Credentials
}

var (
	// ErrNotFound is returned for an unknown account.
	ErrNotFound = errors.New("subtitle provider not found")
	// ErrInvalid is returned for invalid account input.
	ErrInvalid = errors.New("invalid subtitle provider configuration")
	// ErrNameTaken is returned when another account uses the requested name.
	ErrNameTaken = fmt.Errorf("%w: subtitle provider name is already in use", ErrInvalid)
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
			ID: row.ID, Kind: kind, Name: row.Name, Enabled: row.Enabled, Priority: row.Priority,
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
			ID: row.ID, Kind: kind, Name: row.Name, Enabled: row.Enabled, Priority: row.Priority,
			Settings: settings, HasCredentials: row.HasCredentials,
		})
	}
	return accounts, nil
}

func (s *Store) get(ctx context.Context, id int32) (account, error) {
	row, err := s.queries.GetAccount(ctx, id)
	return decodeAccount(row), storageError(ctx, "get account", err)
}

func (s *Store) create(ctx context.Context, kind Kind, change Change) (Config, error) {
	saved := account{Config: Config{Kind: kind}, rawSettings: `{}`}
	if err := saved.apply(change); err != nil {
		return Config{}, err
	}
	err := pgx.BeginFunc(ctx, s.pool, func(transaction pgx.Tx) error {
		queries := s.queries.WithTx(transaction)
		id, err := queries.InsertAccount(ctx, sqlc.InsertAccountParams{
			Kind: sqlc.SubtitleProviderKind(saved.Kind), Name: saved.Name, Enabled: saved.Enabled, Priority: saved.Priority, Settings: saved.rawSettings,
		})
		saved.ID = id
		if err != nil || change.Credentials == nil {
			return err
		}
		return queries.SetAccountSecrets(ctx, sqlc.SetAccountSecretsParams{ID: id, Secrets: s.seal(id, change.Credentials)})
	})
	if err != nil {
		return Config{}, storageError(ctx, "create account", err)
	}
	return saved.Config, nil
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
		if change.Credentials != nil {
			saved.sealed = new(s.seal(id, change.Credentials))
		}
		return queries.UpdateAccount(ctx, sqlc.UpdateAccountParams{
			ID: id, Name: saved.Name, Enabled: saved.Enabled, Priority: saved.Priority, Settings: saved.rawSettings, Secrets: saved.sealed,
		})
	})
	if err != nil {
		return Config{}, storageError(ctx, "update account", err)
	}
	return saved.Config, nil
}

func (s *Store) delete(ctx context.Context, id int32) error {
	rows, err := s.queries.DeleteAccount(ctx, id)
	if err == nil && rows == 0 {
		return ErrNotFound
	}
	return storageError(ctx, "delete account", err)
}

func (a *account) apply(change Change) error {
	if a.Kind != OpenSubtitlesCom && a.Kind != Gestdown {
		return fmt.Errorf("%w: unknown provider kind", ErrInvalid)
	}
	if change.Name != nil {
		a.Name = strings.TrimSpace(*change.Name)
	}
	if a.Name == "" || strings.ContainsRune(a.Name, 0) {
		return fmt.Errorf("%w: name must be nonblank text", ErrInvalid)
	}
	if change.Priority != nil {
		a.Priority = *change.Priority
	}
	if a.Priority < 1 || a.Priority > 50 {
		return fmt.Errorf("%w: priority must be 1–50", ErrInvalid)
	}
	if change.Enabled != nil {
		a.Enabled = *change.Enabled
	}
	if change.Settings != nil {
		if a.Kind != OpenSubtitlesCom && change.Settings.UseHash {
			return fmt.Errorf("%w: this provider does not support movie hashes", ErrInvalid)
		}
		a.Settings = *change.Settings
		encoded, _ := json.Marshal(a.Settings)
		a.rawSettings = string(encoded)
	}
	if creds := change.Credentials; creds != nil {
		if a.Kind != OpenSubtitlesCom || strings.TrimSpace(creds.APIKey) == "" || strings.TrimSpace(creds.Username) == "" || strings.TrimSpace(creds.Password) == "" {
			return fmt.Errorf("%w: a complete set of credentials is required for OpenSubtitles.com only", ErrInvalid)
		}
		a.HasCredentials = true
	}
	return nil
}

func secretsAAD(id int32) string { return "subtitle_providers.secrets:" + strconv.Itoa(int(id)) }

func (s *Store) seal(id int32, credentials *Credentials) string {
	plaintext, _ := json.Marshal(credentials) //nolint:gosec // sealed immediately
	return s.cipher.Seal(plaintext, secretsAAD(id))
}

func storageError(ctx context.Context, operation string, err error) error {
	switch {
	case err == nil, errors.Is(err, ErrInvalid):
		return err
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "subtitle_providers_name_key" {
		return ErrNameTaken
	}
	// PostgreSQL diagnostics can include literal values; keep them out of errors and logs.
	return fmt.Errorf("%w: %s", ErrStorage, operation)
}
