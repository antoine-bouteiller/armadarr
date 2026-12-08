package indexers

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/internal/sqlc"
)

// Create adds a disabled Torznab feed, sealing its API key only after an ID is assigned.
func (s *Store) Create(ctx context.Context, change Change) (Config, error) {
	config := Config{Kind: Torznab, Priority: driverPriority(Torznab), RSS: true}
	if change.Name == nil || len(change.Settings) == 0 {
		return Config{}, fmt.Errorf("%w: Torznab requires a name and feed URL", ErrInvalid)
	}
	if change.Enabled != nil && *change.Enabled {
		return Config{}, fmt.Errorf("%w: new Torznab feeds must be disabled", ErrInvalid)
	}
	credentials, _, err := applyChange(&config, change)
	if err != nil {
		return Config{}, err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.q.WithTx(tx)
		id, err := queries.CreateIndexer(ctx, sqlc.CreateIndexerParams{
			Name: config.Name, LastResort: config.LastResort, Rss: config.RSS, Settings: string(config.Settings),
		})
		if err != nil {
			return err
		}
		config.ID = id
		if !config.HasAPIKey {
			return nil
		}
		return queries.SetIndexerSecrets(ctx, sqlc.SetIndexerSecretsParams{ID: config.ID, Secrets: s.sealCredentials(config.ID, credentials)})
	})
	if err != nil {
		return Config{}, storeError("create indexer", err)
	}
	return config, nil
}

// Update locks the row before merging omitted fields so competing changes cannot overwrite them.
func (s *Store) Update(ctx context.Context, id int32, change Change) (Config, error) {
	var config Config
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.q.WithTx(tx)
		row, err := queries.LockIndexer(ctx, id)
		if err != nil {
			return err
		}
		config = configFromRow(sqlc.GetIndexerRow(row))
		credentials, replace, err := applyChange(&config, change)
		if err != nil {
			return err
		}
		return queries.UpdateIndexer(ctx, sqlc.UpdateIndexerParams{
			ID: id, Name: config.Name, Enabled: config.Enabled, LastResort: config.LastResort, Rss: config.RSS, Settings: string(config.Settings),
			ReplaceSecrets: replace, NewSecrets: s.sealCredentials(id, credentials),
		})
	})
	if err != nil {
		return Config{}, storeError("update indexer", err)
	}
	return config, nil
}

// Delete removes an added feed and its call history. Built-in rows cannot be removed.
func (s *Store) Delete(ctx context.Context, id int32) error {
	deleted, err := s.q.DeleteTorznabIndexer(ctx, id)
	if err != nil || deleted != 0 {
		return storeError("delete indexer", err)
	}
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	return fmt.Errorf("%w: built-in indexers cannot be deleted", ErrPrecondition)
}

func applyChange(config *Config, change Change) (storedCredentials, bool, error) {
	if change.Name != nil {
		if config.Kind != Torznab {
			return storedCredentials{}, false, fmt.Errorf("%w: built-in indexer names cannot be changed", ErrInvalid)
		}
		config.Name = strings.TrimSpace(*change.Name)
		if config.Name == "" || strings.ContainsRune(config.Name, 0) {
			return storedCredentials{}, false, fmt.Errorf("%w: indexer name must be nonblank text", ErrInvalid)
		}
	}
	if change.Enabled != nil {
		config.Enabled = *change.Enabled
	}
	if change.LastResort != nil {
		config.LastResort = *change.LastResort
	}
	if change.RSS != nil {
		config.RSS = *change.RSS
		if config.LastResort && config.RSS {
			return storedCredentials{}, false, fmt.Errorf("%w: RSS is unavailable in the last-resort tier", ErrInvalid)
		}
	} else if config.LastResort {
		config.RSS = false
	}
	if len(change.Settings) != 0 {
		settings, err := validateStoreSettings(config.Kind, change.Settings)
		if err != nil {
			return storedCredentials{}, false, err
		}
		if config.HasAPIKey && change.APIKey == nil && feedURL(config.Settings) != feedURL(settings) {
			change.ClearAPIKey = true
		}
		config.Settings = settings
	}
	return applyCredentialChange(config, change)
}

type storedCredentials struct {
	Passkey string `json:"passkey,omitempty"`
	APIKey  string `json:"api_key,omitempty"`
}

func applyCredentialChange(config *Config, change Change) (storedCredentials, bool, error) {
	var credentials storedCredentials
	passkeyChange := change.Passkey != nil || change.ClearPasskey
	apiKeyChange := change.APIKey != nil || change.ClearAPIKey
	if (passkeyChange && config.Kind != YggReborn) || (apiKeyChange && config.Kind != Torznab) {
		return credentials, false, fmt.Errorf("%w: credential does not match indexer kind", ErrInvalid)
	}
	if change.Passkey != nil {
		if change.ClearPasskey || strings.TrimSpace(*change.Passkey) == "" {
			return credentials, false, fmt.Errorf("%w: supply a nonblank passkey or clear it, not both", ErrInvalid)
		}
		credentials.Passkey = *change.Passkey
		config.HasPasskey = true
	}
	if change.ClearPasskey {
		config.Enabled, config.HasPasskey = false, false
	}
	if change.APIKey != nil {
		if change.ClearAPIKey || strings.TrimSpace(*change.APIKey) == "" {
			return credentials, false, fmt.Errorf("%w: supply a nonblank API key or clear it, not both", ErrInvalid)
		}
		credentials.APIKey = *change.APIKey
		config.HasAPIKey = true
	}
	if change.ClearAPIKey {
		config.HasAPIKey = false
	}
	if config.Kind == YggReborn && config.Enabled && !config.HasPasskey {
		return credentials, false, fmt.Errorf("%w: YggReborn requires a passkey", ErrPrecondition)
	}
	return credentials, passkeyChange || apiKeyChange, nil
}

func secretsAAD(id int32) string { return "indexers.secrets:" + strconv.Itoa(int(id)) }

func (s *Store) sealCredentials(id int32, credentials storedCredentials) *string {
	if credentials == (storedCredentials{}) {
		return nil
	}
	plaintext, _ := json.Marshal(credentials) //nolint:gosec // This JSON is sealed immediately.
	sealed := s.cipher.Seal(plaintext, secretsAAD(id))
	return &sealed
}

func (s *Store) openCredentials(id int32, sealed *string) (json.RawMessage, error) {
	if sealed == nil {
		return nil, nil
	}
	plaintext, err := s.cipher.Open(*sealed, secretsAAD(id))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPrecondition, err)
	}
	return plaintext, nil
}

// OpenSecrets returns credentials for the server's driver session, or nil if none are set.
func (s *Store) OpenSecrets(ctx context.Context, id int32) (json.RawMessage, error) {
	sealed, err := s.q.GetIndexerSecrets(ctx, id)
	if err != nil {
		return nil, storeError("get indexer credentials", err)
	}
	return s.openCredentials(id, sealed)
}

func feedURL(settings json.RawMessage) string {
	var feed torznabStoreSettings
	if json.Unmarshal(settings, &feed) != nil {
		return ""
	}
	return feed.URL
}

// TorznabAPIKey opens the key only for the exact URL read from the same row version as the key.
func (s *Store) TorznabAPIKey(ctx context.Context, id int32, rawURL string) (string, error) {
	row, err := s.q.GetIndexerSettingsAndSecrets(ctx, id)
	if err != nil {
		return "", storeError("get Torznab key", err)
	}
	if row.Kind != sqlc.IndexerKindTorznab {
		return "", fmt.Errorf("%w: indexer is not Torznab", ErrInvalid)
	}
	savedURL := feedURL(json.RawMessage(row.Settings))
	if savedURL == "" {
		return "", fmt.Errorf("%w: stored feed settings are invalid", ErrPrecondition)
	}
	if rawURL != savedURL {
		return "", fmt.Errorf("%w: requested URL must match the saved feed URL", ErrInvalid)
	}
	plaintext, err := s.openCredentials(id, row.Secrets)
	if err != nil || plaintext == nil {
		return "", err
	}
	var credentials storedCredentials
	if err := json.Unmarshal(plaintext, &credentials); err != nil || strings.TrimSpace(credentials.APIKey) == "" {
		return "", fmt.Errorf("%w: stored feed key is invalid", ErrPrecondition)
	}
	return credentials.APIKey, nil
}
