package database_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

func TestDownloadClientIDsAreAssignedByDatabase(t *testing.T) {
	pool := open(t, dbtest.New(t))
	_, err := pool.Exec(t.Context(), `INSERT INTO download_clients (id, name, kind, enabled, settings)
		VALUES (1, 'Explicit', 'qbittorrent', false, '{}')`)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "428C9" {
		t.Fatalf("explicit ID: got %v, want SQLSTATE 428C9", err)
	}

	for i, name := range []string{"First", "Second"} {
		var id int32
		if err := pool.QueryRow(t.Context(), `INSERT INTO download_clients (name, kind, enabled, settings)
			VALUES ($1, 'qbittorrent', false, '{}') RETURNING id`, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if want := int32(i + 1); id != want {
			t.Fatalf("ID for %s = %d, want %d", name, id, want)
		}
	}
}

func TestSharedTypes(t *testing.T) {
	pool := open(t, dbtest.New(t))

	if got := scalar[string](t, pool, "SELECT enum_range(NULL::media_kind)::text"); got != "{movie,series}" {
		t.Fatalf("media_kind = %s", got)
	}
	if got := scalar[int](t, pool, "SELECT count(*) FROM unnest(enum_range(NULL::language))"); got != 184 {
		t.Fatalf("language codes = %d, want the 184 ISO 639-1 codes", got)
	}
	for _, code := range []string{"aa", "fr", "zu"} {
		if !scalar[bool](t, pool, "SELECT '"+code+"'::language IS NOT NULL") {
			t.Fatalf("language %s missing", code)
		}
	}
	if got := scalar[int](t, pool, "SELECT count(*) FROM unnest(enum_range(NULL::quality))"); got != 32 {
		t.Fatalf("qualities = %d, want 32", got)
	}
	if got := scalar[string](t, pool, "SELECT (enum_range(NULL::quality))[32]::text"); got != "Bluray-2160p Remux" {
		t.Fatalf("last quality = %s", got)
	}
}

func TestSettingsTableRestrictsKeysAndSealsPlexLink(t *testing.T) {
	pool := open(t, dbtest.New(t))
	exec := func(query string) error {
		_, err := pool.Exec(t.Context(), query)
		return err
	}

	if err := exec("INSERT INTO settings VALUES ('profiles.trash_sync', '{}')"); err != nil {
		t.Fatal(err)
	}
	if err := exec("INSERT INTO settings VALUES ('unknown.key', '{}')"); err == nil {
		t.Fatal("unknown setting key accepted")
	}
	if err := exec("INSERT INTO settings VALUES ('plex.link', '{\"auth_token\":\"x\"}')"); err == nil {
		t.Fatal("unsealed plex.link accepted")
	}
	if err := exec("INSERT INTO settings VALUES ('plex.link', 'v1:abc')"); err != nil {
		t.Fatal(err)
	}
}

func TestProfilesTablesRequireTrashIDAndKeepNamesUniquePerKind(t *testing.T) {
	pool := open(t, dbtest.New(t))
	exec := func(query string, args ...any) error {
		_, err := pool.Exec(t.Context(), query, args...)
		return err
	}
	profile := func(kind, name string, trashID any) error {
		return exec(`INSERT INTO quality_profiles
			(media_kind, name, upgrade_allowed, items, cutoff, min_format_score, cutoff_format_score, min_upgrade_format_score, trash_id)
			VALUES ($1, $2, true, '[]', 'x', 0, 0, 0, $3)`, kind, name, trashID)
	}
	format := func(kind, name string, trashID any) error {
		return exec(`INSERT INTO custom_formats (media_kind, name, include_in_rename, specifications, trash_id)
			VALUES ($1, $2, false, '[]', $3)`, kind, name, trashID)
	}

	if err := profile("movie", "HD", nil); err == nil {
		t.Fatal("quality profile without trash_id accepted")
	}
	if err := format("movie", "x265", nil); err == nil {
		t.Fatal("custom format without trash_id accepted")
	}
	if err := profile("movie", "HD", "t1"); err != nil {
		t.Fatal(err)
	}
	if err := profile("series", "HD", "t1"); err != nil {
		t.Fatalf("same name and trash_id under another kind: %v", err)
	}
	if err := profile("movie", "HD", "t2"); err == nil {
		t.Fatal("duplicate profile name in a kind accepted")
	}
	if err := profile("movie", "Other", "t1"); err == nil {
		t.Fatal("duplicate profile trash_id in a kind accepted")
	}
	if err := format("movie", "x265", "c1"); err != nil {
		t.Fatal(err)
	}
	if err := format("movie", "x265", "c2"); err == nil {
		t.Fatal("duplicate custom format name in a kind accepted")
	}
}

func TestScoresFollowTheirProfileAndFormat(t *testing.T) {
	pool := open(t, dbtest.New(t))
	profileID := scalar[int32](t, pool, `INSERT INTO quality_profiles
		(media_kind, name, upgrade_allowed, items, cutoff, min_format_score, cutoff_format_score, min_upgrade_format_score, trash_id)
		VALUES ('movie', 'HD', true, '[]', 'x', 0, 0, 0, 't') RETURNING id`)
	formatID := scalar[int32](t, pool, `INSERT INTO custom_formats (media_kind, name, include_in_rename, specifications, trash_id)
		VALUES ('movie', 'x265', false, '[]', 'c') RETURNING id`)
	if _, err := pool.Exec(t.Context(), `INSERT INTO quality_profile_scores VALUES ($1, $2, 50)`, profileID, formatID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "DELETE FROM custom_formats WHERE id = $1", formatID); err != nil {
		t.Fatal(err)
	}
	if got := scalar[int](t, pool, "SELECT count(*) FROM quality_profile_scores"); got != 0 {
		t.Fatalf("scores after deleting their format = %d", got)
	}
}

func TestProfilesMigrationExtendsTaskAndIssueEnums(t *testing.T) {
	pool := open(t, dbtest.New(t))

	if !scalar[bool](t, pool, "SELECT 'profiles.sync'::task_name IS NOT NULL AND 'profiles.sync'::issue_source IS NOT NULL") {
		t.Fatal("profiles.sync missing")
	}
	for _, reason := range []string{
		"guide_unavailable", "unknown_trash_id", "invalid_guide_profile", "profile_in_use", "write_failed",
		"invalid_pattern", "duplicate_custom_format_name", "required_format_excluded", "group_not_applicable",
		"quality_size_out_of_order",
	} {
		if !scalar[bool](t, pool, "SELECT '"+reason+"'::issue_reason IS NOT NULL") {
			t.Fatalf("reason %s missing", reason)
		}
	}
}

func TestQualityProfileTitleCount(t *testing.T) {
	pool := open(t, dbtest.New(t))
	const id, other int32 = 1, 2
	count := func(kind string, profile int32) int64 {
		t.Helper()
		var n int64
		if err := pool.QueryRow(t.Context(), "SELECT quality_profile_title_count($1::media_kind, $2)", kind, profile).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	if n := count("movie", id); n != 0 {
		t.Fatalf("movie count without movies table = %d", n)
	}
	if n := count("series", id); n != 0 {
		t.Fatalf("series count without series table = %d", n)
	}

	// Minimal stand-ins for the library's tables: only the column the helper reads.
	for _, q := range []string{
		"CREATE TABLE movies (quality_profile_id integer NOT NULL)",
		"CREATE TABLE series (quality_profile_id integer NOT NULL)",
	} {
		if _, err := pool.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	for _, fixture := range []struct {
		table string
		id    int32
		n     int
	}{{"movies", id, 2}, {"movies", other, 1}, {"series", id, 3}} {
		for range fixture.n {
			if _, err := pool.Exec(t.Context(), "INSERT INTO "+fixture.table+" VALUES ($1)", fixture.id); err != nil {
				t.Fatal(err)
			}
		}
	}

	if n := count("movie", id); n != 2 {
		t.Fatalf("movie count = %d, want 2", n)
	}
	if n := count("series", id); n != 3 {
		t.Fatalf("series count = %d, want 3", n)
	}
	if n := count("movie", 999); n != 0 {
		t.Fatalf("unused profile count = %d", n)
	}
}
