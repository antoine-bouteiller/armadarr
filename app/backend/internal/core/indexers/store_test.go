package indexers_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func openIndexerStore(t *testing.T) (*indexers.Store, *pgxpool.Pool, *secrets.Cipher) {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cipher, err := secrets.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	return indexers.NewStore(pool, cipher), pool, cipher
}

func TestStoreListsDisabledBuiltinsWithDriverDefaults(t *testing.T) {
	store, _, _ := openIndexerStore(t)
	got, err := store.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := map[indexers.Kind]struct {
		name     string
		priority int32
	}{
		indexers.Knaben:       {"Knaben", 10},
		indexers.EZTV:         {"EZTV", 20},
		indexers.Nyaa:         {"Nyaa.si", 25},
		indexers.LimeTorrents: {"LimeTorrents", 30},
		indexers.YggReborn:    {"YggReborn", 50},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d configs, want %d", len(got), len(want))
	}
	for _, config := range got {
		defaults, exists := want[config.Kind]
		delete(want, config.Kind)
		if !exists || config.Name != defaults.name || config.Priority != defaults.priority || config.Enabled ||
			config.LastResort != (config.Kind == indexers.YggReborn) || config.RSS == config.LastResort ||
			string(config.Settings) != "{}" || config.HasPasskey || config.HasAPIKey || !config.BackoffUntil.IsZero() {
			t.Errorf("unexpected initial config: %+v", config)
		}
	}
}

func storeBuiltin(t *testing.T, store *indexers.Store, kind indexers.Kind) indexers.Config {
	t.Helper()
	configs, err := store.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range configs {
		if c.Kind == kind {
			return c
		}
	}
	t.Fatalf("missing builtin %s", kind)
	return indexers.Config{}
}

func TestStoreBindsStoredPasskeyToTheIndexerRow(t *testing.T) {
	store, pool, cipher := openIndexerStore(t)
	ctx := t.Context()
	config := storeBuiltin(t, store, indexers.YggReborn)
	key := "k-secret"
	if _, err := store.Update(ctx, config.ID, indexers.Change{Passkey: &key}); err != nil {
		t.Fatal(err)
	}
	var sealed string
	if err := pool.QueryRow(ctx, `SELECT secrets FROM indexers WHERE id = $1`, config.ID).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sealed, key) {
		t.Fatal("durable row contains plaintext passkey")
	}
	want := `{"passkey":"k-secret"}`
	if opened, err := cipher.Open(sealed, fmt.Sprintf("indexers.secrets:%d", config.ID)); err != nil || string(opened) != want {
		t.Fatal("passkey did not open under the saved row's AAD")
	}
	opened, err := store.OpenSecrets(ctx, config.ID)
	if err != nil || string(opened) != want {
		t.Fatal("store failed to open saved passkey")
	}
	if _, err := cipher.Open(sealed, fmt.Sprintf("indexers.secrets:%d", config.ID+1)); !errors.Is(err, secrets.ErrUndecryptable) {
		t.Fatal("stored credential could be opened for another row")
	}
}

func TestStoreManagesTorznabFeedsIndependently(t *testing.T) {
	store, _, _ := openIndexerStore(t)
	ctx := t.Context()
	firstName, secondName, key := "First feed", "Second feed", "feed-key"
	first, err := store.Create(ctx, indexers.Change{
		Name: &firstName, APIKey: &key,
		Settings: json.RawMessage(`{"url":"https://first.example/api","movie_categories":[2040]}`),
	})
	if err != nil || first.Kind != indexers.Torznab || first.Enabled || !first.RSS || first.LastResort ||
		first.Priority != 15 || !first.HasAPIKey || first.HasPasskey || strings.Contains(string(first.Settings), key) {
		t.Fatalf("first feed: got %+v, %v", first, err)
	}
	yes := true
	second, err := store.Create(ctx, indexers.Change{
		Name: &secondName, LastResort: &yes,
		Settings: json.RawMessage(`{"url":"https://second.example/api"}`),
	})
	if err != nil || second.ID == first.ID || second.Enabled || second.RSS || !second.LastResort || second.HasAPIKey {
		t.Fatalf("second feed: got %+v, %v", second, err)
	}
	if _, err := store.Update(ctx, second.ID, indexers.Change{Name: &firstName}); !errors.Is(err, indexers.ErrInvalid) {
		t.Fatalf("duplicate rename: got %v, want invalid", err)
	}
	newName := "Renamed first feed"
	changed, err := store.Update(ctx, first.ID, indexers.Change{Name: &newName, ClearAPIKey: true})
	if err != nil || changed.ID != first.ID || changed.Name != newName || changed.HasAPIKey ||
		string(changed.Settings) != string(first.Settings) {
		t.Fatalf("edit first feed: got %+v, %v", changed, err)
	}
	if err := store.Delete(ctx, storeBuiltin(t, store, indexers.Knaben).ID); !errors.Is(err, indexers.ErrPrecondition) {
		t.Fatalf("remove builtin: got %v, want failed precondition", err)
	}
	if err := store.Delete(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, first.ID); !errors.Is(err, indexers.ErrNotFound) {
		t.Fatalf("read deleted feed: got %v, want not found", err)
	}
	configs, err := store.List(ctx)
	if err != nil || len(configs) != 6 {
		t.Fatalf("list after deletion: got %d configs, %v", len(configs), err)
	}
	got, err := store.Get(ctx, second.ID)
	if err != nil || got.Name != secondName || string(got.Settings) != string(second.Settings) {
		t.Fatalf("second feed after independent edits: got %+v, %v", got, err)
	}
}

func TestStoreOnlyOpensTorznabAPIKeyForExactSavedURL(t *testing.T) {
	store, _, _ := openIndexerStore(t)
	ctx := t.Context()
	name, key := "Feed", "key-for-one-host"
	feed, err := store.Create(ctx, indexers.Change{
		Name: &name, APIKey: &key,
		Settings: json.RawMessage(`{"url":"https://feed.example/api"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := store.TorznabAPIKey(ctx, feed.ID, "https://feed.example/api"); err != nil || got != key {
		t.Fatal("saved URL did not open the configured API key")
	}
	for _, other := range []string{"http://feed.example/api", "https://feed.example/api/", "https://other.example/api"} {
		if got, err := store.TorznabAPIKey(ctx, feed.ID, other); !errors.Is(err, indexers.ErrInvalid) || got != "" {
			t.Fatalf("URL mismatch %s: got key? %t, err %v", other, got != "", err)
		}
	}
	if _, err := store.Update(ctx, feed.ID, indexers.Change{ClearAPIKey: true}); err != nil {
		t.Fatal(err)
	}
	if got, err := store.TorznabAPIKey(ctx, feed.ID, "https://feed.example/api"); err != nil || got != "" {
		t.Fatal("saved URL without a key did not return a blank key")
	}
	builtin := storeBuiltin(t, store, indexers.YggReborn)
	if got, err := store.TorznabAPIKey(ctx, builtin.ID, "https://feed.example/api"); !errors.Is(err, indexers.ErrInvalid) || got != "" {
		t.Fatalf("not Torznab: got key? %t, err %v", got != "", err)
	}
}

func TestChangingFeedURLRequiresANewKey(t *testing.T) {
	store, _, _ := openIndexerStore(t)
	ctx := t.Context()
	name, original, replacement := "Local feed", "old-key", "new-key"
	feed, err := store.Create(ctx, indexers.Change{Name: &name, APIKey: &original, Settings: json.RawMessage(`{"url":"https://first.example/feed"}`)})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		settings, url, want string
		key                 *string
	}{
		{`{"url":"https://first.example/feed","movie_categories":[2000]}`, "https://first.example/feed", original, nil},
		{`{"url":"https://second.example/feed"}`, "https://second.example/feed", "", nil},
		{`{"url":"https://third.example/feed"}`, "https://third.example/feed", replacement, &replacement},
	} {
		row, err := store.Update(ctx, feed.ID, indexers.Change{Settings: json.RawMessage(tc.settings), APIKey: tc.key})
		if err != nil {
			t.Fatal(err)
		}
		got, err := store.TorznabAPIKey(ctx, feed.ID, tc.url)
		if err != nil || got != tc.want || row.HasAPIKey != (tc.want != "") {
			t.Fatalf("wrong credential binding after changing settings to %s", tc.url)
		}
	}
}

func TestStoreRejectsCredentialedURLsAndWrongDriverSettings(t *testing.T) {
	store, _, _ := openIndexerStore(t)
	nyaa := storeBuiltin(t, store, indexers.Nyaa)
	knaben := storeBuiltin(t, store, indexers.Knaben)
	name := "Rejected feed"
	for _, tc := range []struct {
		name     string
		id       int32
		settings string
	}{
		{"Torznab requires a URL", 0, `{}`},
		{"URL user info", 0, `{"url":"https://user:k-secret@feed.example/api"}`},
		{"encoded credential parameter", 0, `{"url":"https://feed.example/api?%41PIKEY=k-secret"}`},
		{"wrong Torznab category ID", 0, `{"url":"https://feed.example/api","movie_categories":[0]}`},
		{"malformed settings", nyaa.ID, `{"filter":"2"}`},
		{"wrong Nyaa category", nyaa.ID, `{"category":"1_5"}`},
		{"wrong Nyaa filter", nyaa.ID, `{"filter":3}`},
		{"built-in mirror credential parameter", nyaa.ID, `{"url":"https://mirror.example/?passkey=k-secret"}`},
		{"unsupported settings", knaben.ID, `{"url":"https://mirror.example"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			change := indexers.Change{Settings: json.RawMessage(tc.settings)}
			var err error
			if tc.id == 0 {
				change.Name = &name
				_, err = store.Create(t.Context(), change)
			} else {
				_, err = store.Update(t.Context(), tc.id, change)
			}
			if !errors.Is(err, indexers.ErrInvalid) || strings.Contains(err.Error(), "k-secret") {
				t.Fatalf("got %v, want invalid settings without a secret", err)
			}
		})
	}
	if updated, err := store.Update(t.Context(), nyaa.ID, indexers.Change{
		Settings: json.RawMessage(`{"url":"https://mirror.example","category":"1_2","filter":2}`),
	}); err != nil || !strings.Contains(string(updated.Settings), `"category":"1_2"`) {
		t.Fatalf("valid Nyaa settings: got %+v, %v", updated, err)
	}
}

func TestStoreDoesNotPersistShadowedURLFields(t *testing.T) {
	store, pool, _ := openIndexerStore(t)
	name := "Feed"
	feed, err := store.Create(t.Context(), indexers.Change{
		Name:     &name,
		Settings: json.RawMessage(`{"url":"https://feed.example/api?apikey=k-secret","url":"https://feed.example/api"}`),
	})
	if errors.Is(err, indexers.ErrInvalid) {
		return // Rejecting repeated fields also prevents them from entering the stored settings.
	}
	if err != nil {
		t.Fatal(err)
	}
	var saved string
	if err := pool.QueryRow(t.Context(), `SELECT settings FROM indexers WHERE id = $1`, feed.ID).Scan(&saved); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(saved, "k-secret") || strings.Contains(string(feed.Settings), "k-secret") {
		t.Fatal("the shadowed setting exposed a credential")
	}
}

func TestStoreConcurrentPartialUpdatesRetainBothChanges(t *testing.T) {
	store, pool, _ := openIndexerStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	knaben := storeBuiltin(t, store, indexers.Knaben)
	// Hold the row until both writes are waiting. A read/modify/write without locking
	// its read would let both writers compute their patches from the same old state.
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(ctx) //nolint:errcheck // Commit closes the transaction on the success path.
	if _, err := holder.Exec(ctx, `SELECT id FROM indexers WHERE id = $1 FOR UPDATE`, knaben.ID); err != nil {
		t.Fatal(err)
	}
	yes, no := true, false
	results := make(chan error, 2)
	for _, change := range []indexers.Change{{Enabled: &yes}, {RSS: &no}} {
		go func() {
			_, err := store.Update(ctx, knaben.ID, change)
			results <- err
		}()
	}
	for {
		var waiting int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatalf("wait for concurrent updates: %v", err)
		}
		if waiting == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := holder.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.Get(ctx, knaben.ID)
	if err != nil || !got.Enabled || got.RSS {
		t.Fatalf("parallel updates: got %+v, %v; want enabled with RSS off", got, err)
	}
}
