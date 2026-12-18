package providers

import (
	"bytes"
	"encoding/json"
	"errors"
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

func updateAccount(t *testing.T, domain *Providers, kind Kind, change Change) Config {
	t.Helper()
	list, err := domain.List(t.Context())
	must(t, err)
	for _, saved := range list {
		if saved.Kind == kind {
			updated, err := domain.Update(t.Context(), saved.ID, change)
			must(t, err)
			return updated
		}
	}
	t.Fatalf("missing seeded account for %s", kind)
	return Config{}
}

func TestAccountCredentialsAreSealedAndRetainedOnEdit(t *testing.T) {
	store, pool, cipher := openStore(t)
	ctx := t.Context()
	domain := New(store, nil, Clients{})
	credentials := Credentials{APIKey: "fixture-key", Username: "fixture-login", Password: "fixture-password"}
	account := updateAccount(t, domain, OpenSubtitlesCom, Change{Credentials: &credentials})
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
	_, err = domain.Update(ctx, account.ID, Change{Settings: &Settings{UseHash: false}})
	must(t, err)
	var after string
	must(t, pool.QueryRow(ctx, `SELECT secrets FROM subtitle_providers WHERE id = $1`, account.ID).Scan(&after))
	if after != sealed {
		t.Fatal("settings-only edit did not retain sealed credentials")
	}
	list, err := domain.List(ctx)
	must(t, err)
	public, err := json.Marshal(list)
	must(t, err)
	for _, value := range []string{sealed, credentials.APIKey, credentials.Password} {
		if bytes.Contains(public, []byte(value)) {
			t.Fatal("account list contains a credential")
		}
	}
	if list[0].Username != credentials.Username {
		t.Fatalf("listed username = %q, want %q", list[0].Username, credentials.Username)
	}
	_, err = pool.Exec(ctx, `UPDATE subtitle_providers SET secrets = 'v1:AAAA' WHERE id = $1`, account.ID)
	must(t, err)
	list, err = domain.List(ctx)
	must(t, err)
	if !list[0].HasCredentials || list[0].Username != "" {
		t.Fatalf("undecryptable account = %+v, want credentials without a username", list[0])
	}
	if _, err := domain.Update(ctx, list[1].ID, Change{Credentials: &credentials}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("credentials accepted by wrong kind: %v", err)
	}
}

func TestAnonymousAccountNeedsOnlyAnAPIKey(t *testing.T) {
	store, _, _ := openStore(t)
	ctx := t.Context()
	domain := New(store, nil, Clients{})
	account := updateAccount(t, domain, OpenSubtitlesCom, Change{Credentials: &Credentials{APIKey: "fixture-key", Username: " ", Password: " "}})
	if !account.HasCredentials || account.Username != "" {
		t.Fatalf("anonymous account = %+v, want credentials without a username", account)
	}
	enabled, err := domain.Update(ctx, account.ID, Change{Enabled: new(true)})
	if err != nil || !enabled.Enabled {
		t.Fatalf("enable anonymous account = %+v, %v", enabled, err)
	}
	for _, credentials := range []Credentials{
		{Username: "fixture-login", Password: "fixture-password"},
		{APIKey: "fixture-key", Username: "fixture-login"},
		{APIKey: "fixture-key", Password: "fixture-password"},
	} {
		if _, err := domain.Update(ctx, account.ID, Change{Credentials: &credentials}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("incomplete credentials %+v accepted: %v", credentials, err)
		}
	}
}

func TestStatsClampRetentionAndPruneOnlyOlderRows(t *testing.T) {
	store, pool, _ := openStore(t)
	ctx := t.Context()
	domain := New(store, nil, Clients{})
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	domain.now = func() time.Time { return now }
	boundary := now.Add(-90 * 24 * time.Hour)
	_, err := pool.Exec(ctx, `INSERT INTO subtitle_provider_calls (subtitle_provider_id, occurred_at, kind, query, elapsed_ms)
		SELECT id, age, 'test', '', elapsed FROM subtitle_providers
		CROSS JOIN (VALUES ($1::timestamptz, 1), ($2::timestamptz, 5)) AS calls(age, elapsed)
		WHERE kind = 'gestdown'`, boundary, boundary.Add(-time.Second))
	must(t, err)
	stats, err := domain.Stats(ctx, boundary.Add(-time.Hour))
	must(t, err)
	if len(stats) != 2 || stats[1].MeanResponse != time.Millisecond {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	must(t, domain.Prune(ctx))
	var count int
	var oldest time.Time
	must(t, pool.QueryRow(ctx, `SELECT count(*), min(occurred_at) FROM subtitle_provider_calls`).Scan(&count, &oldest))
	if count != 1 || !oldest.Equal(boundary) {
		t.Fatalf("retained %d rows, oldest %s, want 1 and cutoff %s", count, oldest, boundary)
	}
}
