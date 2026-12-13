package database_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

const fixtureLock = 7341

// heldFixture is a migration that blocks until the test releases fixtureLock.
var heldFixture = fstest.MapFS{"00001_held.sql": {Data: fmt.Appendf(nil, `-- +goose Up
SELECT pg_advisory_xact_lock(%d);
CREATE TABLE fixture (id int);
INSERT INTO fixture VALUES (1);
`, fixtureLock)}}

func scalar[T any](t *testing.T, pool *pgxpool.Pool, query string) T {
	t.Helper()
	var v T
	if err := pool.QueryRow(t.Context(), query).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// waitForLockWaiter returns once a session waits for fixtureLock.
func waitForLockWaiter(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	query := fmt.Sprintf("SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND objid = %d AND NOT granted", fixtureLock)
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if scalar[int](t, pool, query) > 0 {
			return
		}
	}
	t.Fatal("no migration waited for the fixture lock")
}

func TestMigrateWithoutMigrationsLeavesDatabaseUnchanged(t *testing.T) {
	pool := open(t, dbtest.NewUnmigrated(t))

	if err := database.MigrateFS(t.Context(), pool, fstest.MapFS{".gitkeep": {}}); err != nil {
		t.Fatal(err)
	}
	if tables := scalar[int](t, pool, "SELECT count(*) FROM pg_tables WHERE schemaname = 'public'"); tables != 0 {
		t.Fatalf("public tables = %d, want 0", tables)
	}
}

func TestConcurrentMigratorsApplyMigrationOnce(t *testing.T) {
	cfg := dbtest.NewUnmigrated(t)
	first, second, observer := open(t, cfg), open(t, cfg), open(t, cfg)
	holder, err := observer.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(holder.Release)
	if _, err := holder.Exec(t.Context(), "SELECT pg_advisory_lock($1)", fixtureLock); err != nil {
		t.Fatal(err)
	}

	// Bounded rather than tied to the test, so failing early still lets cleanup close the pools.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 30*time.Second)
	t.Cleanup(cancel)
	results := make(chan error, 2)
	go func() { results <- database.MigrateFS(ctx, first, heldFixture) }()
	waitForLockWaiter(t, observer)
	go func() { results <- database.MigrateFS(ctx, second, heldFixture) }()
	select {
	case err := <-results:
		t.Fatalf("a migrator returned while the fixture was held: %v", err)
	case <-time.After(1500 * time.Millisecond):
	}

	if _, err := holder.Exec(t.Context(), "SELECT pg_advisory_unlock($1)", fixtureLock); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatalf("migrator: %v", err)
		}
	}
	if rows := scalar[int](t, observer, "SELECT count(*) FROM fixture"); rows != 1 {
		t.Fatalf("fixture rows = %d, want 1", rows)
	}
	if recorded := scalar[int](t, observer, "SELECT count(*) FROM goose_db_version WHERE version_id = 1"); recorded != 1 {
		t.Fatalf("fixture recorded %d times, want once", recorded)
	}
}

func TestMigrateReportsFailingMigration(t *testing.T) {
	pool := open(t, dbtest.NewUnmigrated(t))
	failing := fstest.MapFS{"00001_failing.sql": {Data: []byte("-- +goose Up\nSELECT 1/0;\n")}}

	if err := database.MigrateFS(t.Context(), pool, failing); err == nil {
		t.Fatal("MigrateFS succeeded with a failing migration")
	}
}

func TestLocalizationClearsLegacyIssuesAndAllowsNewReasons(t *testing.T) {
	ctx := t.Context()
	pool := open(t, dbtest.NewUnmigrated(t))
	db := stdlib.OpenDB(*pool.Config().ConnConfig)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("migrations"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 20); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO issues (source, scope, subject, reason, message, first_seen_at, dismissed_at)
		VALUES ('library.scan', '1', '/mnt/usb/movies', 'root_folder_unavailable', 'Root unavailable', now(), now())`); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if count := scalar[int](t, pool, "SELECT count(*) FROM issues"); count != 0 {
		t.Fatalf("issues after upgrade = %d, want none", count)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO issues (source, scope, subject, reason, params, first_seen_at)
		VALUES ('library.scan', '1', '/mnt/usb/movies', 'root_folder_unreadable', '{"error":"permission denied"}', now())`); err != nil {
		t.Fatal(err)
	}
	if count := scalar[int](t, pool, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'issues' AND column_name = 'message'`); count != 0 {
		t.Fatal("issues still has a message column after upgrade")
	}
	if count := scalar[int](t, pool, `SELECT count(*) FROM pg_enum WHERE enumtypid = 'issue_reason'::regtype AND enumlabel = 'root_folder_unavailable'`); count != 0 {
		t.Fatal("issue_reason still accepts root_folder_unavailable after upgrade")
	}
}

func TestMigrationSessionStateDoesNotReachPool(t *testing.T) {
	pool := open(t, dbtest.NewUnmigrated(t))
	setsTimeout := fstest.MapFS{"00001_timeout.sql": {Data: []byte(
		"-- +goose NO TRANSACTION\n-- +goose Up\nSET statement_timeout = 1234;\n")}}

	if err := database.MigrateFS(t.Context(), pool, setsTimeout); err != nil {
		t.Fatal(err)
	}
	if timeout := scalar[string](t, pool, "SHOW statement_timeout"); timeout != "0" {
		t.Fatalf("pool statement_timeout = %s, want the default", timeout)
	}
}

func TestNotificationsUpgradeMarksExistingHistoryNotified(t *testing.T) {
	ctx := t.Context()
	pool := open(t, dbtest.NewUnmigrated(t))
	db := stdlib.OpenDB(*pool.Config().ConnConfig)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("migrations"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 22); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
		VALUES ('movie','Test',true,'[]','DVD',0,0,0,'test');
		INSERT INTO movies(tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
		VALUES (1,'Movie','movie','','en','en','/movies/1','released',1,now());
		INSERT INTO history(occurred_at,event,movie_id,source_title,data) VALUES
		('2024-01-02 03:04:05+00','grabbed',1,'old grab','{}'),('2024-02-03 04:05:06+00','imported',1,'old import','{}')`); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}

	if marked := scalar[int](t, pool, "SELECT count(*) FROM history WHERE notified_at = occurred_at"); marked != 2 {
		t.Fatalf("history rows marked with their event time = %d, want both", marked)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO history(occurred_at,event,movie_id,source_title,data) VALUES (now(),'grabbed',1,'new grab','{}')`); err != nil {
		t.Fatal(err)
	}
	if pending := scalar[int](t, pool, "SELECT count(*) FROM history WHERE notified_at IS NULL"); pending != 1 {
		t.Fatalf("pending history after a new event = %d, want 1", pending)
	}
}
