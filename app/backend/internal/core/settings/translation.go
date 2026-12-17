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

// ErrInvalidTranslationSettings indicates an update that failed engine configuration validation.
var ErrInvalidTranslationSettings = errors.New("invalid translation settings")

// TranslationConfig is the sealed document, for use by the translation job only.
type TranslationConfig struct {
	GoogleWebPriority int                     `json:"google_web_priority"`
	Gemini            GeminiTranslationConfig `json:"gemini"`
}

// GeminiTranslationConfig holds the credentials and model used by Gemini.
type GeminiTranslationConfig struct {
	Priority int    `json:"priority"`
	Model    string `json:"model"`
	APIKey   string `json:"api_key"`
}

// TranslationSettings is the operator-visible settings view, without credentials.
type TranslationSettings struct {
	GoogleWebPriority int
	GeminiPriority    int
	GeminiModel       string
	GeminiAPIKeySet   bool
}

// TranslationUpdate replaces the priorities and model. A nil key keeps the saved key.
type TranslationUpdate struct {
	GoogleWebPriority int
	GeminiPriority    int
	GeminiModel       string
	GeminiAPIKey      *string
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

// ValidateTranslationConfig applies the same engine constraints to updates and new chains.
func ValidateTranslationConfig(googlePriority, geminiPriority int, model, apiKey string) error {
	switch {
	case googlePriority < 0 || geminiPriority < 0:
		return fmt.Errorf("%w: priorities cannot be negative", ErrInvalidTranslationSettings)
	case geminiPriority > 0 && geminiPriority == googlePriority:
		return fmt.Errorf("%w: enabled priorities must be distinct", ErrInvalidTranslationSettings)
	case geminiPriority > 0 && (strings.TrimSpace(model) == "" || strings.TrimSpace(apiKey) == ""):
		return fmt.Errorf("%w: enabled Gemini requires an API key and model", ErrInvalidTranslationSettings)
	default:
		return nil
	}
}

// Load returns a validated run snapshot, including the Gemini key. Absence means disabled.
func (s *TranslationStore) Load(ctx context.Context) (TranslationConfig, error) {
	cfg, err := s.read(ctx, sqlc.New(s.pool))
	if err != nil {
		return TranslationConfig{}, err
	}
	if err := ValidateTranslationConfig(cfg.GoogleWebPriority, cfg.Gemini.Priority, cfg.Gemini.Model, cfg.Gemini.APIKey); err != nil {
		return TranslationConfig{}, errors.New("invalid saved translation settings")
	}
	return cfg, nil
}

// Get returns the settings without the Gemini key.
func (s *TranslationStore) Get(ctx context.Context) (TranslationSettings, error) {
	cfg, err := s.Load(ctx)
	return cfg.view(), err
}

// Update merges the optional key, validates the result, and seals the whole document.
func (s *TranslationStore) Update(ctx context.Context, update TranslationUpdate) (TranslationSettings, error) {
	var next TranslationConfig
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		// Lock the setting rather than the row, which might not exist yet.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, translationAAD); err != nil {
			return fmt.Errorf("lock translation settings: %w", err)
		}
		queries := sqlc.New(tx)
		current, err := s.read(ctx, queries)
		if err != nil {
			return err
		}
		key := current.Gemini.APIKey
		if update.GeminiAPIKey != nil {
			key = strings.TrimSpace(*update.GeminiAPIKey)
		}
		model := strings.TrimSpace(update.GeminiModel)
		if err := ValidateTranslationConfig(update.GoogleWebPriority, update.GeminiPriority, model, key); err != nil {
			return err
		}
		next = TranslationConfig{
			GoogleWebPriority: update.GoogleWebPriority,
			Gemini:            GeminiTranslationConfig{Priority: update.GeminiPriority, Model: model, APIKey: key},
		}
		plain, err := json.Marshal(next)
		if err != nil {
			return errors.New("encode translation settings")
		}
		return queries.UpsertSetting(ctx, sqlc.UpsertSettingParams{Key: translationKey, Value: s.cipher.Seal(plain, translationAAD)})
	})
	if err != nil {
		return TranslationSettings{}, fmt.Errorf("update translation settings: %w", err)
	}
	return next.view(), nil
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
	var cfg *TranslationConfig
	if err := json.Unmarshal(plain, &cfg); err != nil || cfg == nil {
		return TranslationConfig{}, errors.New("decode translation settings")
	}
	return *cfg, nil
}

func (cfg TranslationConfig) view() TranslationSettings {
	return TranslationSettings{
		GoogleWebPriority: cfg.GoogleWebPriority,
		GeminiPriority:    cfg.Gemini.Priority,
		GeminiModel:       cfg.Gemini.Model,
		GeminiAPIKeySet:   strings.TrimSpace(cfg.Gemini.APIKey) != "",
	}
}
