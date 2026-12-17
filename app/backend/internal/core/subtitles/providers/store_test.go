package providers

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func openStore(t *testing.T) (*Store, *pgxpool.Pool, *secrets.Cipher) {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.New(t))
	must(t, err)
	t.Cleanup(pool.Close)
	cipher, err := secrets.New(make([]byte, 32))
	must(t, err)
	return NewStore(pool, cipher), pool, cipher
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestAccountCredentialsAreWriteOnlyAndRetainedOnEdit(t *testing.T) {
	store, pool, cipher := openStore(t)
	ctx := t.Context()
	domain := New(store, nil, Clients{})
	credentials := Credentials{APIKey: "fixture-key", Username: "fixture-login", Password: "fixture-password"}
	account, err := domain.Create(ctx, OpenSubtitlesCom, Change{Name: new("Movies"), Priority: new(int32(10)), Settings: &Settings{UseHash: true}, Credentials: &credentials})
	must(t, err)
	if account.Enabled || !account.HasCredentials || !account.Settings.UseHash {
		t.Fatalf("created account = %+v", account)
	}
	var sealed string
	must(t, pool.QueryRow(ctx, `SELECT secrets FROM subtitle_providers WHERE id = $1`, account.ID).Scan(&sealed))
	if !strings.HasPrefix(sealed, "v1:") || strings.Contains(sealed, credentials.Password) {
		t.Fatal("credentials were not sealed")
	}
	plaintext, err := cipher.Open(sealed, "subtitle_providers.secrets:"+strconv.FormatInt(int64(account.ID), 10))
	must(t, err)
	var opened Credentials
	must(t, json.Unmarshal(plaintext, &opened))
	if opened != credentials {
		t.Fatal("credentials did not round trip")
	}
	updated, err := domain.Update(ctx, account.ID, Change{Priority: new(int32(25))})
	must(t, err)
	var after string
	must(t, pool.QueryRow(ctx, `SELECT secrets FROM subtitle_providers WHERE id = $1`, account.ID).Scan(&after))
	if after != sealed || updated.Priority != 25 {
		t.Fatal("priority-only edit did not retain sealed credentials")
	}
	other, err := domain.Create(ctx, Gestdown, Change{Name: new("Shows"), Priority: new(int32(1)), Enabled: new(true)})
	must(t, err)
	list, err := domain.List(ctx)
	must(t, err)
	if len(list) != 2 || list[0] != other || list[1] != updated {
		t.Fatalf("ordered accounts = %+v", list)
	}
	public, err := json.Marshal(list)
	must(t, err)
	for _, value := range []string{sealed, credentials.APIKey, credentials.Username, credentials.Password} {
		if bytes.Contains(public, []byte(value)) {
			t.Fatal("account list contains a credential")
		}
	}
	if _, err := domain.Update(ctx, other.ID, Change{Name: new("Movies")}); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("duplicate name: %v", err)
	}
	if _, err := domain.Update(ctx, other.ID, Change{Priority: new(int32(51))}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("out-of-range priority: %v", err)
	}
	if _, err := domain.Update(ctx, other.ID, Change{Credentials: &credentials}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("credentials accepted by wrong kind: %v", err)
	}
	must(t, domain.Delete(ctx, other.ID))
	list, err = domain.List(ctx)
	must(t, err)
	if !slices.Equal(list, []Config{updated}) {
		t.Fatalf("accounts after deletion = %+v", list)
	}
}

func TestStatsUseRollingWindowsAndPruneOnlyOlderRows(t *testing.T) {
	store, pool, _ := openStore(t)
	ctx := t.Context()
	domain := New(store, nil, Clients{})
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	domain.now = func() time.Time { return now }
	account, err := domain.Create(ctx, Gestdown, Change{Name: new("Shows"), Priority: new(int32(1))})
	must(t, err)
	for i, age := range []time.Duration{12 * time.Hour, 48 * time.Hour, 8 * 24 * time.Hour, 31 * 24 * time.Hour, 91 * 24 * time.Hour} {
		kind := []string{"test", "auth", "download", "interactive_search", "automatic_search"}[i]
		_, err := pool.Exec(ctx, `INSERT INTO subtitle_provider_calls (subtitle_provider_id, occurred_at, kind, query, elapsed_ms)
			VALUES ($1, $2, $3, '', 1)`, account.ID, now.Add(-age), kind)
		must(t, err)
	}
	stats, err := domain.Stats(ctx)
	must(t, err)
	if len(stats) != 1 || stats[0].ProviderID != account.ID {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	want := []WindowStats{
		{Days: 1, Calls: 1, Tests: 1},
		{Days: 7, Calls: 2, Tests: 1, Auth: 1},
		{Days: 30, Calls: 3, Tests: 1, Auth: 1, Downloads: 1},
		{Days: 90, Calls: 4, Tests: 1, Auth: 1, Downloads: 1, InteractiveSearches: 1},
	}
	if !slices.Equal(stats[0].Windows, want) {
		t.Fatalf("windows = %+v, want %+v", stats[0].Windows, want)
	}
	boundary := now.Add(-90 * 24 * time.Hour)
	_, err = pool.Exec(ctx, `INSERT INTO subtitle_provider_calls (subtitle_provider_id, occurred_at, kind, query, elapsed_ms)
		VALUES ($1, $2, 'test', '', 1)`, account.ID, boundary)
	must(t, err)
	must(t, domain.Prune(ctx))
	var count int
	var oldest time.Time
	must(t, pool.QueryRow(ctx, `SELECT count(*), min(occurred_at) FROM subtitle_provider_calls`).Scan(&count, &oldest))
	if count != 5 || !oldest.Equal(boundary) {
		t.Fatalf("retained %d rows, oldest %s, want 5 and cutoff %s", count, oldest, boundary)
	}
}
