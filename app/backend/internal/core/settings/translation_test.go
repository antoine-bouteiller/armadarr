package settings_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

const translationAAD = "settings.value:subtitles.translation"

func translationCipher(t *testing.T) *secrets.Cipher {
	t.Helper()
	cipher, err := secrets.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return cipher
}

func TestTranslationSettingsAreSealedAndKeepOmittedFields(t *testing.T) {
	_, pool := newStore(t)
	cipher := translationCipher(t)
	store := settings.NewTranslationStore(pool, cipher)
	ctx := t.Context()
	if cfg, err := store.Load(ctx); err != nil || cfg != (settings.TranslationConfig{}) {
		t.Fatalf("absent setting: want no providers and no error, got error %v", err)
	}

	const key = "g-secret"
	want := settings.TranslationConfig{Gemini: settings.GeminiTranslationConfig{Enabled: true, Model: "gemini-test", APIKey: key}}
	got, err := store.Update(ctx, settings.TranslationUpdate{GeminiEnabled: new(true), GeminiModel: new(" gemini-test "), GeminiAPIKey: new(key)})
	if err != nil || got != want {
		t.Fatalf("Update did not save the trimmed Gemini settings: %v", err)
	}
	want.GoogleTranslate.Enabled = true
	if got, err = store.Update(ctx, settings.TranslationUpdate{GoogleTranslate: new(true)}); err != nil || got != want {
		t.Fatalf("enabling Google Translate changed Gemini: %v", err)
	}
	want.Gemini.Enabled = false
	if got, err = store.Update(ctx, settings.TranslationUpdate{GeminiEnabled: new(false)}); err != nil || got != want {
		t.Fatalf("disabling Gemini changed another setting: %v", err)
	}
	if got, err = store.Load(ctx); err != nil || got != want {
		t.Fatalf("Load did not return the last update: %v", err)
	}
	var raw string
	if err := pool.QueryRow(ctx, `SELECT value FROM settings WHERE key = 'subtitles.translation'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(raw, "v1:") || strings.Contains(raw, key) {
		t.Fatal("row does not contain a raw, sealed envelope")
	}
}

func TestTranslationSettingsKeepProvidersEnabledByAPositivePriority(t *testing.T) {
	_, pool := newStore(t)
	cipher := translationCipher(t)
	store := settings.NewTranslationStore(pool, cipher)
	ctx := t.Context()
	for _, tc := range []struct {
		name, document string
		google, gemini bool
	}{
		{"both", `{"google_web_priority":1,"gemini":{"priority":2,"model":"m","api_key":"k"}}`, true, true},
		{"Gemini only", `{"google_web_priority":0,"gemini":{"priority":3,"model":"m","api_key":"k"}}`, false, true},
		{"neither", `{"google_web_priority":0,"gemini":{"priority":0,"model":"m","api_key":"k"}}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := pool.Exec(ctx, `INSERT INTO settings VALUES ('subtitles.translation', $1)
				ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, cipher.Seal([]byte(tc.document), translationAAD)); err != nil {
				t.Fatal(err)
			}
			want := settings.TranslationConfig{
				Gemini:          settings.GeminiTranslationConfig{Enabled: tc.gemini, Model: "m", APIKey: "k"},
				GoogleTranslate: settings.GoogleTranslationConfig{Enabled: tc.google},
			}
			if cfg, err := store.Load(ctx); err != nil || cfg != want {
				t.Fatalf("Load lost a saved setting: %v", err)
			}
			// The old priority must not enable a provider again once it is switched off.
			if _, err := store.Update(ctx, settings.TranslationUpdate{GeminiEnabled: new(false)}); err != nil {
				t.Fatal(err)
			}
			want.Gemini.Enabled = false
			if cfg, err := store.Load(ctx); err != nil || cfg != want {
				t.Fatalf("Load after disabling Gemini: %v", err)
			}
		})
	}
}

func TestTranslationSettingsRejectInvalidWritesWithoutReplacingTheEnvelope(t *testing.T) {
	_, pool := newStore(t)
	store := settings.NewTranslationStore(pool, translationCipher(t))
	ctx := t.Context()
	if _, err := store.Update(ctx, settings.TranslationUpdate{GeminiEnabled: new(true)}); !errors.Is(err, settings.ErrTranslationCredentials) {
		t.Fatalf("enabling an unconfigured Gemini = %v; want missing credentials", err)
	}
	const secret = "g-secret"
	if _, err := store.Update(ctx, settings.TranslationUpdate{GeminiAPIKey: new(secret)}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(ctx, settings.TranslationUpdate{GeminiEnabled: new(true)}); !errors.Is(err, settings.ErrTranslationCredentials) {
		t.Fatalf("enabling Gemini without a model = %v; want missing credentials", err)
	}
	if _, err := store.Update(ctx, settings.TranslationUpdate{GeminiEnabled: new(true), GeminiModel: new("gemini-test")}); err != nil {
		t.Fatal(err)
	}
	readEnvelope := func() string {
		t.Helper()
		var raw string
		if err := pool.QueryRow(ctx, `SELECT value FROM settings WHERE key = 'subtitles.translation'`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		return raw
	}
	sealed := readEnvelope()
	for name, update := range map[string]settings.TranslationUpdate{
		"blank model": {GeminiModel: new(" \t ")},
		"blank key":   {GeminiAPIKey: new(" \t ")},
	} {
		_, err := store.Update(ctx, update)
		if !errors.Is(err, settings.ErrInvalidTranslationSettings) || strings.Contains(err.Error(), secret) {
			t.Fatalf("%s: want a safe validation error", name)
		}
		if readEnvelope() != sealed {
			t.Fatalf("%s replaced the stored envelope", name)
		}
	}
	cfg, err := store.Update(ctx, settings.TranslationUpdate{ClearGeminiKey: true})
	if want := (settings.TranslationConfig{Gemini: settings.GeminiTranslationConfig{Model: "gemini-test"}}); err != nil || cfg != want {
		t.Fatalf("clearing the key must also disable Gemini: %v", err)
	}
}

func TestTranslationSettingsUnreadableDocumentIsAnError(t *testing.T) {
	_, pool := newStore(t)
	cipher := translationCipher(t)
	store := settings.NewTranslationStore(pool, cipher)
	ctx := t.Context()
	for name, envelope := range map[string]string{
		"corrupt envelope":      "v1:not valid base64",
		"wrong AAD":             cipher.Seal([]byte(`{"google_translate":{"enabled":true}}`), "settings.value:plex.link"),
		"invalid JSON":          cipher.Seal([]byte(`{"api_key":"must-not-leak"`), translationAAD),
		"invalid configuration": cipher.Seal([]byte(`{"gemini":{"enabled":true}}`), translationAAD),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := pool.Exec(ctx, `INSERT INTO settings VALUES ('subtitles.translation', $1)
				ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, envelope); err != nil {
				t.Fatal(err)
			}
			cfg, err := store.Load(t.Context())
			if cfg != (settings.TranslationConfig{}) || err == nil || strings.Contains(err.Error(), "must-not-leak") {
				t.Fatal("want a safe load error and no partial config")
			}
		})
	}
}

func TestTranslationUpdatesMergeAgainstTheLatestKeyEvenOnFirstWrite(t *testing.T) {
	_, pool := newStore(t)
	cipher := translationCipher(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	// Hold the first update immediately before insertion, while the database still has no row.
	if _, err := pool.Exec(ctx, `CREATE FUNCTION hold_translation_write() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN PERFORM pg_advisory_xact_lock(74823); RETURN NEW; END $$;
		CREATE TRIGGER hold_translation_write BEFORE INSERT ON settings FOR EACH ROW EXECUTE FUNCTION hold_translation_write()`); err != nil {
		t.Fatal(err)
	}
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(t.Context()) }()
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_xact_lock(74823)"); err != nil {
		t.Fatal(err)
	}

	start := func(update settings.TranslationUpdate) <-chan error {
		done := make(chan error, 1)
		go func() {
			_, err := settings.NewTranslationStore(pool, cipher).Update(ctx, update)
			done <- err
		}()
		return done
	}
	waitForBlockedWrites := func(want int, done <-chan error) {
		t.Helper()
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case err := <-done:
				t.Fatalf("update finished before the lock was released: %v", err)
			case <-ctx.Done():
				t.Fatalf("timed out waiting for %d blocked updates", want)
			case <-ticker.C:
				var count int
				if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
					WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&count); err != nil {
					t.Fatal(err)
				}
				if count == want {
					return
				}
			}
		}
	}

	key := "latest-key"
	first := start(settings.TranslationUpdate{GeminiEnabled: new(true), GeminiModel: new("first-model"), GeminiAPIKey: &key})
	waitForBlockedWrites(1, first)
	second := start(settings.TranslationUpdate{GoogleTranslate: new(true), GeminiModel: new("second-model")})
	waitForBlockedWrites(2, second)
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	for _, done := range []<-chan error{first, second} {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	cfg, err := settings.NewTranslationStore(pool, cipher).Load(ctx)
	if err != nil || !cfg.GoogleTranslate.Enabled || !cfg.Gemini.Enabled || cfg.Gemini.Model != "second-model" || cfg.Gemini.APIKey != key {
		t.Fatalf("the second update did not keep the first update's key: %v", err)
	}
}
