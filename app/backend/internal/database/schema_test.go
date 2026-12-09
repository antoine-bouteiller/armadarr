package database_test

import (
	"errors"
	"io/fs"
	"os"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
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

func TestGrabDestinationMigrationElectsTheOldestEnabledClient(t *testing.T) {
	pool := open(t, dbtest.NewUnmigrated(t))
	migrateThrough(t, pool, "0000[1-9]_*.sql")
	migrateThrough(t, pool, "00010_*.sql")
	if _, err := pool.Exec(t.Context(), `INSERT INTO download_clients (name, kind, enabled, settings) VALUES
		('Disabled', 'qbittorrent', false, '{}'),
		('Zebra', 'qbittorrent', true, '{}'),
		('Alpha', 'qbittorrent', true, '{}')`); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	if got := scalar[string](t, pool, `SELECT string_agg(name, ',') FROM download_clients WHERE is_default`); got != "Zebra" {
		t.Fatalf("default after upgrading = %q, want Zebra", got)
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
	pool := open(t, dbtest.NewUnmigrated(t))
	// Run the same database through the pre-library and post-library schemas.
	migrateThrough(t, pool, "0000[1-6]_*.sql")
	const id, other, seriesID int32 = 1, 2, 3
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

	if err := database.Migrate(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`INSERT INTO quality_profiles (media_kind, name, upgrade_allowed, items, cutoff, min_format_score, cutoff_format_score, min_upgrade_format_score, trash_id)
		 VALUES ('movie', 'HD', true, '[]', '', 0, 0, 0, 'hd'), ('movie', 'SD', true, '[]', '', 0, 0, 0, 'sd'), ('series', 'HD', true, '[]', '', 0, 0, 0, 'hd')`,
		`INSERT INTO movies (tmdb_id, title, clean_title, overview, original_language, metadata_language, path, minimum_availability, quality_profile_id, added_at)
		 SELECT n, 'Movie', 'movie', '', 'en', 'en', '/movies/' || n, 'released', CASE WHEN n < 3 THEN 1 ELSE 2 END, now() FROM generate_series(1, 3) n`,
		`INSERT INTO series (tmdb_id, tvdb_id, title, clean_title, overview, original_language, metadata_language, status, series_type, path, season_folder, quality_profile_id, added_at)
		 SELECT n, n, 'Show', 'show', '', 'en', 'en', 'continuing', 'standard', '/series/' || n, true, 3, now() FROM generate_series(1, 3) n`,
	} {
		if _, err := pool.Exec(t.Context(), query); err != nil {
			t.Fatal(err)
		}
	}

	if n := count("movie", id); n != 2 {
		t.Fatalf("movie count = %d, want 2", n)
	}
	if n := count("series", seriesID); n != 3 {
		t.Fatalf("series count = %d, want 3", n)
	}
	if n := count("series", id); n != 0 {
		t.Fatalf("series count for movie profile = %d", n)
	}
	if n := count("movie", other); n != 1 {
		t.Fatalf("other movie count = %d, want 1", n)
	}
	if n := count("movie", 999); n != 0 {
		t.Fatalf("unused profile count = %d", n)
	}
}

func TestLanguagesMigrationBackfillsTitlesAndReplacesFrenchProfileKey(t *testing.T) {
	pool := open(t, dbtest.NewUnmigrated(t))
	migrateThrough(t, pool, "0000[1-7]_*.sql")
	for _, query := range []string{
		`INSERT INTO quality_profiles (media_kind, name, upgrade_allowed, items, cutoff, min_format_score, cutoff_format_score, min_upgrade_format_score, trash_id)
		 VALUES ('movie', 'HD', true, '[]', '', 0, 0, 0, 'hd'), ('series', 'HD', true, '[]', '', 0, 0, 0, 'hd')`,
		`INSERT INTO movies (tmdb_id, title, clean_title, overview, original_language, path, minimum_availability, quality_profile_id, added_at)
		 VALUES (1, 'Intouchables', 'intouchables', '', 'fr', '/movies/1', 'released', 1, now())`,
		`INSERT INTO series (tmdb_id, tvdb_id, title, clean_title, overview, original_language, status, series_type, path, season_folder, quality_profile_id, added_at)
		 VALUES (2, 2, 'Show', 'show', '', 'en', 'continuing', 'standard', '/series/2', true, 2, now())`,
		`INSERT INTO settings VALUES ('subtitles.french_profile', '{}'), ('plex.link', 'v1:abc')`,
	} {
		if _, err := pool.Exec(t.Context(), query); err != nil {
			t.Fatal(err)
		}
	}

	if err := database.Migrate(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	if got := scalar[string](t, pool, "SELECT (SELECT metadata_language::text FROM movies) || (SELECT metadata_language::text FROM series)"); got != "enen" {
		t.Fatalf("backfilled metadata languages = %s, want en for both", got)
	}
	if got := scalar[string](t, pool, "SELECT string_agg(key::text, ',' ORDER BY key) FROM settings"); got != "plex.link" {
		t.Fatalf("settings keys = %s, want only plex.link", got)
	}
	if scalar[bool](t, pool, "SELECT to_regclass('language_profiles') IS NOT NULL") {
		t.Fatal("language_profiles still exists")
	}
	if _, err := pool.Exec(t.Context(), "INSERT INTO settings VALUES ('library.languages', '{}')"); err != nil {
		t.Fatal(err)
	}
	_, err := pool.Exec(t.Context(), "UPDATE settings SET value = '{}' WHERE key = 'plex.link'")
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Fatalf("unsealed plex.link: got %v, want SQLSTATE 23514", err)
	}
}

// migrateThrough applies only the migrations matching pattern, so a test can seed an older schema.
func migrateThrough(t *testing.T, pool *pgxpool.Pool, pattern string) {
	t.Helper()
	source := os.DirFS("migrations")
	paths, err := fs.Glob(source, pattern)
	if err != nil {
		t.Fatal(err)
	}
	migrations := fstest.MapFS{}
	for _, path := range paths {
		data, err := fs.ReadFile(source, path)
		if err != nil {
			t.Fatal(err)
		}
		migrations[path] = &fstest.MapFile{Data: data}
	}
	if err := database.MigrateFS(t.Context(), pool, migrations); err != nil {
		t.Fatal(err)
	}
}

func TestForeignKeysLeadAnIndex(t *testing.T) {
	pool := open(t, dbtest.New(t))
	missing := scalar[[]string](t, pool, `SELECT ARRAY(
		SELECT conrelid::regclass::text || '.' || conname FROM pg_constraint c
		WHERE contype = 'f' AND connamespace = 'public'::regnamespace
		AND NOT EXISTS (
			SELECT FROM pg_index i WHERE i.indrelid = c.conrelid AND i.indisvalid AND i.indpred IS NULL
			AND i.indnkeyatts >= cardinality(c.conkey)
			AND i.indkey[0:cardinality(c.conkey)-1] = c.conkey
		) ORDER BY 1)`)
	if len(missing) != 0 {
		t.Fatalf("foreign keys without a leading index: %v", missing)
	}
}

func TestActivityForeignKeyDeleteActions(t *testing.T) {
	pool := open(t, dbtest.New(t))
	exec := func(query string) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), query); err != nil {
			t.Fatal(err)
		}
	}
	count := func(query string, want int) {
		t.Helper()
		if got := scalar[int](t, pool, query); got != want {
			t.Fatalf("%s = %d, want %d", query, got, want)
		}
	}
	exec(`INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
		VALUES ('movie','Test',true,'[]','DVD',0,0,0,'test'),('series','Test',true,'[]','DVD',0,0,0,'test');
		INSERT INTO movies(tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
		VALUES (1,'Movie','movie','','en','en','/movies/1','released',1,now());
		INSERT INTO series(tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at)
		VALUES (2,2,'Show','show','','en','en','continuing','standard','/tv/show',true,2,now());
		INSERT INTO seasons VALUES (1,1,true);
		INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview) VALUES (1,1,1,1,'Episode','');
		INSERT INTO download_clients(name,kind,enabled,settings) VALUES ('One','qbittorrent',false,'{}'),('Two','qbittorrent',false,'{}');
		INSERT INTO history(occurred_at,event,movie_id,series_id,episode_id,source_title,data) VALUES
		(now(),'grabbed',1,NULL,NULL,'movie','{}'),(now(),'grabbed',NULL,1,NULL,'series','{}'),(now(),'grabbed',NULL,1,1,'episode','{}');
		INSERT INTO release_blocklist(movie_id,series_id,source_title,indexer_id,quality,message,blocked_at) VALUES
		(1,NULL,'movie',1,'DVD','blocked',now()),(NULL,1,'series',1,'DVD','blocked',now());
		INSERT INTO activity_links(client_id,item_id,movie_id,series_id,episode_ids,origin,source_title,info_hash,indexer_id,quality) VALUES
		(1,'movie',1,NULL,'{}','grabbed','movie','v1',1,'DVD'),(1,'series',NULL,1,'{1}','grabbed','series','v2',1,'DVD'),
		(2,'other',1,NULL,'{}','grabbed','movie','v3',1,'DVD');`)
	exec(`DELETE FROM indexers WHERE id=1`)
	count(`SELECT count(*) FROM release_blocklist WHERE indexer_id IS NULL`, 2)
	count(`SELECT count(*) FROM activity_links WHERE indexer_id IS NULL`, 3)
	exec(`DELETE FROM download_clients WHERE id=2`)
	count(`SELECT count(*) FROM activity_links`, 2)
	exec(`DELETE FROM episodes WHERE id=1`)
	count(`SELECT count(*) FROM history WHERE series_id=1`, 1)
	count(`SELECT count(*) FROM activity_links WHERE series_id=1`, 1)
	exec(`DELETE FROM series WHERE id=1`)
	count(`SELECT count(*) FROM history`, 1)
	count(`SELECT count(*) FROM release_blocklist`, 1)
	count(`SELECT count(*) FROM activity_links`, 1)
	exec(`DELETE FROM movies WHERE id=1`)
	count(`SELECT count(*) FROM history`, 0)
	count(`SELECT count(*) FROM release_blocklist`, 0)
	count(`SELECT count(*) FROM activity_links`, 0)
}
