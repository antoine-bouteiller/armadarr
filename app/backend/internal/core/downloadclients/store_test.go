package downloadclients_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func openPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestMigrationRejectsUnsealedCredentials(t *testing.T) {
	pool := openPool(t)
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO download_clients (id, name, kind, enabled, settings)
		VALUES ('018fca2c-e0d5-711b-a690-e887339ea581', 'Test', 'qbittorrent', false, '{}')`); err != nil {
		t.Fatal(err)
	}
	_, err := pool.Exec(t.Context(), `UPDATE download_clients SET secrets = '{"password":"plaintext"}'`)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Fatalf("write of unsealed credentials: got %v, want check violation", err)
	}
}

func newCipher(t *testing.T, fill byte) *secrets.Cipher {
	t.Helper()
	cipher, err := secrets.New(bytes.Repeat([]byte{fill}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return cipher
}

func createClient(t *testing.T, store *downloadclients.Store, name string, credentials json.RawMessage) downloadclients.Client {
	t.Helper()
	client, err := store.Create(t.Context(), downloadclients.Client{
		Name: name, Kind: downloadclients.KindQbittorrent, Enabled: true,
		Settings: json.RawMessage(`{"url":"http://seedbox.example","username":"admin"}`),
	}, credentials)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestStoreCreatesClientsWithPublicSettingsAndSealedCredentials(t *testing.T) {
	pool := openPool(t)
	cipher := newCipher(t, 1)
	store := downloadclients.NewStore(pool, cipher)
	credentials := json.RawMessage(`{"password":"hunter2"}`)
	seedbox := createClient(t, store, "Seedbox", credentials)
	nas := createClient(t, store, "NAS", nil)
	if seedbox.ID.Version() != 7 || seedbox.ID.Variant() != uuid.RFC4122 || nas.ID.Version() != 7 || seedbox.ID == nas.ID {
		t.Fatalf("client IDs are not distinct UUIDv7 values: %s, %s", seedbox.ID, nas.ID)
	}
	if seedbox.Kind != downloadclients.KindQbittorrent || !seedbox.Enabled || !seedbox.HasPassword || nas.HasPassword {
		t.Fatalf("unexpected create results: %+v, %+v", seedbox, nas)
	}

	var settings string
	var sealed *string
	if err := pool.QueryRow(t.Context(), `SELECT settings, secrets FROM download_clients WHERE id = $1`, seedbox.ID).Scan(&settings, &sealed); err != nil {
		t.Fatal(err)
	}
	if want := `{"url":"http://seedbox.example","username":"admin"}`; settings != want {
		t.Fatalf("stored settings = %q, want %q", settings, want)
	}
	if sealed == nil || !strings.HasPrefix(*sealed, "v1:") || strings.Contains(*sealed, "hunter2") {
		t.Fatal("stored credentials are not sealed")
	}
	plaintext, err := cipher.Open(*sealed, "download_clients.secrets:"+seedbox.ID.String())
	if err != nil || !bytes.Equal(plaintext, credentials) {
		t.Fatal("stored credentials did not open under the client row's namespace")
	}

	// Reopening with another key must let the operator see which client needs repair.
	wrongKey := downloadclients.NewStore(pool, newCipher(t, 2))
	listed, err := wrongKey.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 || listed[0].ID != nas.ID || listed[0].HasPassword ||
		listed[1].ID != seedbox.ID || !listed[1].HasPassword || string(listed[1].Settings) != settings {
		t.Fatalf("unexpected sorted list with wrong key: %+v", listed)
	}
	got, err := wrongKey.Get(t.Context(), seedbox.ID)
	if err != nil || got.ID != seedbox.ID || !got.HasPassword || string(got.Settings) != settings {
		t.Fatalf("Get with wrong key = %+v, %v", got, err)
	}
	if _, err := wrongKey.OpenSecrets(t.Context(), seedbox.ID); !errors.Is(err, downloadclients.ErrUndecryptable) ||
		!errors.Is(err, secrets.ErrUndecryptable) || err.Error() != "stored credentials cannot be decrypted, enter them again" {
		t.Fatalf("OpenSecrets with wrong key = %v", err)
	}
}

func TestStoreRetainsReplacesAndClearsCredentials(t *testing.T) {
	pool := openPool(t)
	original := downloadclients.NewStore(pool, newCipher(t, 1))
	otherKey := downloadclients.NewStore(pool, newCipher(t, 2))
	oldCredentials := json.RawMessage(`{"password":"old-secret"}`)
	client := createClient(t, original, "Seedbox", oldCredentials)
	client.Name = "New name"
	client.Enabled = false
	client.Settings = json.RawMessage(`{"url":"http://second.example"}`)

	retained, err := otherKey.Update(t.Context(), client, nil)
	if err != nil || !retained.HasPassword || retained.ID != client.ID || retained.Name != client.Name ||
		retained.Kind != client.Kind || retained.Enabled || !bytes.Equal(retained.Settings, client.Settings) {
		t.Fatalf("retaining update = %+v, %v", retained, err)
	}
	if got, err := original.OpenSecrets(t.Context(), client.ID); err != nil || !bytes.Equal(got, oldCredentials) {
		t.Fatal("omitting replacement did not preserve the original credentials under their original key")
	}

	newCredentials := json.RawMessage(`{"password":"new-secret"}`)
	if updated, err := otherKey.Update(t.Context(), retained, &newCredentials); err != nil || !updated.HasPassword {
		t.Fatalf("replacement update = %+v, %v", updated, err)
	}
	if got, err := otherKey.OpenSecrets(t.Context(), client.ID); err != nil || !bytes.Equal(got, newCredentials) {
		t.Fatal("replacement credentials did not open under the new key")
	}

	var emptyCredentials json.RawMessage
	if updated, err := otherKey.Update(t.Context(), retained, &emptyCredentials); err != nil || updated.HasPassword {
		t.Fatalf("clearing update = %+v, %v", updated, err)
	}
	if got, err := otherKey.OpenSecrets(t.Context(), client.ID); err != nil || got != nil {
		t.Fatalf("OpenSecrets after clear: nil = %t, error = %v", got == nil, err)
	}
}

func TestStoreRejectsDuplicateNamesAndKindChanges(t *testing.T) {
	store := downloadclients.NewStore(openPool(t), newCipher(t, 1))
	first := createClient(t, store, "Seedbox", nil)
	second := createClient(t, store, "NAS", nil)
	if _, err := store.Create(t.Context(), first, nil); !errors.Is(err, downloadclients.ErrNameTaken) {
		t.Fatalf("duplicate create = %v, want ErrNameTaken", err)
	}

	second.Name = first.Name
	if _, err := store.Update(t.Context(), second, nil); !errors.Is(err, downloadclients.ErrNameTaken) {
		t.Fatalf("duplicate update = %v, want ErrNameTaken", err)
	}
	second.Name = "Another name"
	second.Kind = "another-kind"
	if _, err := store.Update(t.Context(), second, nil); !errors.Is(err, downloadclients.ErrKindChanged) {
		t.Fatalf("kind change = %v, want ErrKindChanged", err)
	}
	if got, err := store.Get(t.Context(), second.ID); err != nil || got.Name != "NAS" || got.Kind != downloadclients.KindQbittorrent {
		t.Fatalf("failed updates changed the row: %+v, %v", got, err)
	}
}

func TestStoreReturnsNotFoundAfterDeletion(t *testing.T) {
	store := downloadclients.NewStore(openPool(t), newCipher(t, 1))
	client := createClient(t, store, "Seedbox", nil)
	if err := store.Delete(t.Context(), client.ID); err != nil {
		t.Fatal(err)
	}
	listed, err := store.List(t.Context())
	if err != nil || len(listed) != 0 {
		t.Fatalf("List after deletion = %+v, %v", listed, err)
	}

	_, getErr := store.Get(t.Context(), client.ID)
	_, openErr := store.OpenSecrets(t.Context(), client.ID)
	_, updateErr := store.Update(t.Context(), client, nil)
	deleteErr := store.Delete(t.Context(), client.ID)
	for method, err := range map[string]error{"Get": getErr, "OpenSecrets": openErr, "Update": updateErr, "Delete": deleteErr} {
		if !errors.Is(err, downloadclients.ErrClientNotFound) {
			t.Errorf("%s after deletion = %v, want ErrClientNotFound", method, err)
		}
	}
}
