package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

const (
	translationKey = "subtitles.translation"
	translationAAD = "settings.value:" + translationKey
)

var (
	// ErrInvalidTranslationSettings indicates a blank model or API key.
	ErrInvalidTranslationSettings = errors.New("invalid translation settings")
	// ErrTranslationCredentials indicates that Gemini lacks the API key or model it needs to run.
	ErrTranslationCredentials = errors.New("an API key and a model are required to use Gemini")
)

// TranslationConfig is the sealed document. It holds the Gemini key, so it never leaves the server.
type TranslationConfig struct {
	Gemini          GeminiTranslationConfig `json:"gemini"`
	GoogleTranslate GoogleTranslationConfig `json:"google_translate"`
}

// GeminiTranslationConfig holds the credentials and model used by Gemini.
type GeminiTranslationConfig struct {
	Enabled bool   `json:"enabled"`
	Model   string `json:"model"`
	APIKey  string `json:"api_key"`
}

// GoogleTranslationConfig holds the Google Translate web settings.
type GoogleTranslationConfig struct {
	Enabled bool `json:"enabled"`
}

// Ready reports whether Gemini has everything it needs to run.
func (cfg GeminiTranslationConfig) Ready() bool {
	return strings.TrimSpace(cfg.Model) != "" && strings.TrimSpace(cfg.APIKey) != ""
}

// Validate rejects an enabled Gemini that cannot run.
func (cfg TranslationConfig) Validate() error {
	if cfg.Gemini.Enabled && !cfg.Gemini.Ready() {
		return ErrTranslationCredentials
	}
	return nil
}

// TranslationUpdate changes only the supplied fields. Clearing the Gemini key also disables Gemini.
type TranslationUpdate struct {
	GeminiEnabled   *bool
	GeminiModel     *string
	GeminiAPIKey    *string
	ClearGeminiKey  bool
	GoogleTranslate *bool
}

// TranslationStore reads and updates the sealed subtitle translation setting.
type TranslationStore struct {
	pool   *pgxpool.Pool
	cipher *secrets.Cipher
}

// NewTranslationStore returns a store for the sealed translation document.
func NewTranslationStore(pool *pgxpool.Pool, cipher *secrets.Cipher) *TranslationStore {
	return &TranslationStore{pool: pool, cipher: cipher}
}

// Load returns the validated settings, including the Gemini key. Absence means disabled.
func (s *TranslationStore) Load(ctx context.Context) (TranslationConfig, error) {
	cfg, err := s.read(ctx, sqlc.New(s.pool))
	if err != nil {
		return TranslationConfig{}, err
	}
	if cfg.Validate() != nil {
		return TranslationConfig{}, errors.New("invalid saved translation settings")
	}
	return cfg, nil
}

// Update merges the supplied fields, validates the result, and seals the whole document.
func (s *TranslationStore) Update(ctx context.Context, update TranslationUpdate) (TranslationConfig, error) {
	var next TranslationConfig
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		queries := sqlc.New(tx)
		if err := queries.LockTranslationSetting(ctx, translationAAD); err != nil {
			return fmt.Errorf("lock translation settings: %w", err)
		}
		var err error
		if next, err = s.read(ctx, queries); err != nil {
			return err
		}
		if err := next.apply(update); err != nil {
			return err
		}
		plain, err := json.Marshal(next)
		if err != nil {
			return errors.New("encode translation settings")
		}
		return queries.UpsertSetting(ctx, sqlc.UpsertSettingParams{Key: translationKey, Value: s.cipher.Seal(plain, translationAAD)})
	})
	if err != nil {
		return TranslationConfig{}, fmt.Errorf("update translation settings: %w", err)
	}
	return next, nil
}

func (cfg *TranslationConfig) apply(update TranslationUpdate) error {
	if update.GoogleTranslate != nil {
		cfg.GoogleTranslate.Enabled = *update.GoogleTranslate
	}
	if update.GeminiEnabled != nil {
		cfg.Gemini.Enabled = *update.GeminiEnabled
	}
	for _, field := range []struct{ value, saved *string }{
		{update.GeminiModel, &cfg.Gemini.Model},
		{update.GeminiAPIKey, &cfg.Gemini.APIKey},
	} {
		if field.value == nil {
			continue
		}
		if *field.saved = strings.TrimSpace(*field.value); *field.saved == "" {
			return ErrInvalidTranslationSettings
		}
	}
	if update.ClearGeminiKey {
		cfg.Gemini.Enabled, cfg.Gemini.APIKey = false, ""
	}
	return cfg.Validate()
}

func (s *TranslationStore) read(ctx context.Context, queries *sqlc.Queries) (TranslationConfig, error) {
	raw, err := queries.GetSetting(ctx, translationKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return TranslationConfig{}, nil
	}
	if err != nil {
		return TranslationConfig{}, fmt.Errorf("read translation settings: %w", err)
	}
	plain, err := s.cipher.Open(raw, translationAAD)
	if err != nil {
		return TranslationConfig{}, fmt.Errorf("open translation settings: %w", err)
	}
	cfg, err := decodeTranslationConfig(plain)
	if err != nil {
		return TranslationConfig{}, errors.New("decode translation settings")
	}
	return cfg, nil
}

// decodeTranslationConfig also reads documents saved when a positive priority enabled a provider.
// They are sealed, so a SQL migration cannot rewrite them.
func decodeTranslationConfig(plain []byte) (TranslationConfig, error) {
	var cfg *TranslationConfig
	if err := json.Unmarshal(plain, &cfg); err != nil || cfg == nil {
		return TranslationConfig{}, errors.New("not a translation settings document")
	}
	var legacy struct {
		GoogleWebPriority int `json:"google_web_priority"`
		Gemini            struct {
			Priority int `json:"priority"`
		} `json:"gemini"`
	}
	if err := json.Unmarshal(plain, &legacy); err != nil {
		return TranslationConfig{}, err
	}
	cfg.GoogleTranslate.Enabled = cfg.GoogleTranslate.Enabled || legacy.GoogleWebPriority > 0
	cfg.Gemini.Enabled = cfg.Gemini.Enabled || legacy.Gemini.Priority > 0
	return *cfg, nil
}
