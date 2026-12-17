package settings_test

import (
	"bytes"
	"context"
	"encoding/json"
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

func TestTranslationSettingsAreSealedAndKeepAnOmittedKey(t *testing.T) {
	_, pool := newStore(t)
	cipher := translationCipher(t)
	store := settings.NewTranslationStore(pool, cipher)
	ctx := t.Context()
	if cfg, err := store.Load(ctx); err != nil || cfg != (settings.TranslationConfig{}) {
		t.Fatalf("absent setting: want no engines and no error, got error %v", err)
	}

	key := "g-secret"
	write := settings.TranslationUpdate{GoogleWebPriority: 2, GeminiPriority: 1, GeminiModel: "gemini-test", GeminiAPIKey: &key}
	updated, err := store.Update(ctx, write)
	want := settings.TranslationSettings{GoogleWebPriority: 2, GeminiPriority: 1, GeminiModel: "gemini-test", GeminiAPIKeySet: true}
	if err != nil || updated != want {
		t.Fatalf("Update = %+v, %v; want %+v", updated, err, want)
	}
	if view, err := store.Get(ctx); err != nil || view != want {
		t.Fatalf("Get = %+v, %v; want %+v", view, err, want)
	}

	write.GoogleWebPriority, write.GeminiPriority, write.GeminiAPIKey = 1, 2, nil
	want.GoogleWebPriority, want.GeminiPriority = 1, 2
	updated, err = store.Update(ctx, write)
	if err != nil || updated != want {
		t.Fatalf("Update with omitted key = %+v, %v; want %+v", updated, err, want)
	}
	if cfg, err := store.Load(ctx); err != nil || cfg.GoogleWebPriority != 1 || cfg.Gemini.Priority != 2 || cfg.Gemini.Model != "gemini-test" || cfg.Gemini.APIKey != key {
		t.Fatalf("reordered config did not retain the key and model: %v", err)
	}
	var raw string
	if err := pool.QueryRow(ctx, `SELECT value FROM settings WHERE key = 'subtitles.translation'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(raw, "v1:") || strings.Contains(raw, key) {
		t.Fatal("row does not contain a raw, sealed envelope")
	}
	plain, err := cipher.Open(raw, translationAAD)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(plain, &doc); err != nil {
		t.Fatal("envelope does not open to a JSON document")
	}
	if len(doc) != 2 || string(doc["google_web_priority"]) != "1" {
		t.Fatal("sealed document did not use the prescribed top-level fields")
	}
	var gemini map[string]json.RawMessage
	if err := json.Unmarshal(doc["gemini"], &gemini); err != nil || len(gemini) != 3 ||
		string(gemini["priority"]) != "2" || string(gemini["model"]) != `"gemini-test"` || string(gemini["api_key"]) != `"g-secret"` {
		t.Fatal("sealed document did not use the prescribed Gemini fields")
	}
}

func TestTranslationSettingsRejectInvalidWritesWithoutReplacingTheEnvelope(t *testing.T) {
	_, pool := newStore(t)
	store := settings.NewTranslationStore(pool, translationCipher(t))
	ctx := t.Context()
	secret, blank, empty := "g-secret", " \t ", ""
	original := settings.TranslationUpdate{GoogleWebPriority: 2, GeminiPriority: 1, GeminiModel: "gemini-test", GeminiAPIKey: &secret}
	if _, err := store.Update(ctx, original); err != nil {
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
	for _, update := range []struct {
		name           string
		google, gemini int
		model          string
		key            *string
	}{
		{"negative Google priority", -1, 1, "gemini-test", nil},
		{"negative Gemini priority", 2, -1, "gemini-test", nil},
		{"duplicate priorities", 1, 1, "gemini-test", nil},
		{"blank model", 2, 1, blank, nil},
		{"blank key", 2, 1, "gemini-test", &blank},
		{"clear enabled key", 2, 1, "gemini-test", &empty},
	} {
		t.Run(update.name, func(t *testing.T) {
			_, err := store.Update(t.Context(), settings.TranslationUpdate{
				GoogleWebPriority: update.google,
				GeminiPriority:    update.gemini,
				GeminiModel:       update.model,
				GeminiAPIKey:      update.key,
			})
			if !errors.Is(err, settings.ErrInvalidTranslationSettings) || strings.Contains(err.Error(), secret) {
				t.Fatal("want a safe validation error")
			}
			if readEnvelope() != sealed {
				t.Fatal("invalid update replaced the stored envelope")
			}
		})
	}
	original.GeminiPriority, original.GeminiAPIKey = 0, &empty
	view, err := store.Update(ctx, original)
	if err != nil || view.GeminiPriority != 0 || view.GeminiAPIKeySet {
		t.Fatalf("disable and clear = %+v, %v; want disabled with no key", view, err)
	}
	if cfg, err := store.Load(ctx); err != nil || cfg.Gemini.APIKey != "" {
		t.Fatalf("key was not cleared: %v", err)
	}
}

func TestTranslationSettingsUnreadableDocumentIsAnError(t *testing.T) {
	_, pool := newStore(t)
	cipher := translationCipher(t)
	store := settings.NewTranslationStore(pool, cipher)
	ctx := t.Context()
	for name, envelope := range map[string]string{
		"corrupt envelope":      "v1:not valid base64",
		"wrong AAD":             cipher.Seal([]byte(`{"google_web_priority":1}`), "settings.value:plex.link"),
		"invalid JSON":          cipher.Seal([]byte(`{"api_key":"must-not-leak"`), translationAAD),
		"invalid configuration": cipher.Seal([]byte(`{"google_web_priority":-3}`), translationAAD),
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
	first := start(settings.TranslationUpdate{GeminiPriority: 1, GeminiModel: "first-model", GeminiAPIKey: &key})
	waitForBlockedWrites(1, first)
	second := start(settings.TranslationUpdate{GoogleWebPriority: 1, GeminiPriority: 2, GeminiModel: "second-model"})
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
	if err != nil || cfg.GoogleWebPriority != 1 || cfg.Gemini.Priority != 2 || cfg.Gemini.Model != "second-model" || cfg.Gemini.APIKey != key {
		t.Fatalf("the second update did not keep the first update's key: %v", err)
	}
}
