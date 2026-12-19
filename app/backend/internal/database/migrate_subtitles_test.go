package database_test

import (
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

func TestSubtitlesUpgradePreservesSealedSettingsAndSidecarsWithUnknownIdentity(t *testing.T) {
	ctx := t.Context()
	pool := open(t, dbtest.NewUnmigrated(t))
	db := stdlib.OpenDB(*pool.Config().ConnConfig)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("migrations"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 23); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO settings VALUES ('plex.link', 'v1:old-sealed-value');
		INSERT INTO quality_profiles (media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
		VALUES ('movie','HD',true,'[]','DVD',0,0,0,'hd');
		INSERT INTO movies (tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
		VALUES (1,'Movie','movie','','fr','en','/movies/1','released',1,now());
		INSERT INTO media_files (movie_id,path,size_bytes,modified_at,quality,quality_revision,added_at)
		VALUES (1,'/movies/1/Movie.mkv',50,now(),'DVD',1,now());
		INSERT INTO subtitle_files (media_file_id,path,language,forced,hearing_impaired,origin,size_bytes,modified_at,added_at)
		VALUES (1,'/movies/1/Movie.en.srt','en',false,false,'external',25,'2026-01-02 03:04:05.123456+00',now()),
		       (1,'/movies/1/Movie.fr.srt','fr',false,false,'provider',25,now(),now());`); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if got := scalar[string](t, pool, `SELECT value FROM settings WHERE key = 'plex.link'`); got != "v1:old-sealed-value" {
		t.Fatalf("existing plex.link value = %q", got)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO settings VALUES ('subtitles.translation', 'v2:new-sealed-value')`); err != nil {
		t.Fatalf("sealed subtitles.translation rejected: %v", err)
	}
	for _, key := range []string{"plex.link", "subtitles.translation"} {
		_, err := pool.Exec(ctx, `UPDATE settings SET value = '{}' WHERE key = $1`, key)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Errorf("unsealed %s: got %v, want check violation", key, err)
		}
	}
	if got := scalar[int](t, pool, `SELECT count(*) FROM subtitle_files WHERE origin = 'external'
		AND provider IS NULL AND provider_subtitle_id IS NULL AND verdict IS NULL AND device IS NULL AND inode IS NULL`); got != 2 {
		t.Fatalf("preserved unattributed sidecars with unknown identity = %d, want 2", got)
	}
	if got := scalar[bool](t, pool, `SELECT size_bytes = 25 AND modified_at = '2026-01-02 03:04:05.123456+00'
		FROM subtitle_files WHERE id = 1 AND path = '/movies/1/Movie.en.srt'`); !got {
		t.Fatal("existing sidecar ID, path, size or mtime changed on upgrade")
	}
}

func TestMissingSubtitleIssuesMoveToTheirSidecarPathOnUpgrade(t *testing.T) {
	ctx := t.Context()
	pool := open(t, dbtest.NewUnmigrated(t))
	db := stdlib.OpenDB(*pool.Config().ConnConfig)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("migrations"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 24); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO issues (source,scope,subject,reason,params,first_seen_at) VALUES
		('subtitles.search','movie/1','/movies/1.5/Movie.mkv','missing_subtitle','{"language":"en"}',now()),
		('subtitles.check','movie/1','/movies/1.5/Movie.en.srt','unverified_subtitle','{"language":"en"}',now())`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 25); err != nil {
		t.Fatal(err)
	}
	if got := scalar[string](t, pool, `SELECT string_agg(subject, ',' ORDER BY id) FROM issues`); got != "/movies/1.5/Movie.en.srt,/movies/1.5/Movie.en.srt" {
		t.Fatalf("subjects after upgrade = %q", got)
	}
}

func TestHeldBackMissingSubtitleIssuesAreDroppedOnUpgrade(t *testing.T) {
	ctx := t.Context()
	pool := open(t, dbtest.NewUnmigrated(t))
	db := stdlib.OpenDB(*pool.Config().ConnConfig)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("migrations"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 26); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO issues (source,scope,subject,reason,params,first_seen_at) VALUES
		('subtitles.search','movie/1','/movies/1/Movie.en.srt','missing_subtitle','{"language":"en","alert":"false"}',now()),
		('subtitles.search','movie/1','/movies/1/Movie.fr.srt','missing_subtitle','{"language":"fr","alert":"true"}',now()),
		('subtitles.check','movie/1','/movies/1/Movie.de.srt','unverified_subtitle','{"language":"de"}',now())`); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if got := scalar[string](t, pool, `SELECT string_agg(subject || ' ' || params::text, ',' ORDER BY id) FROM issues`); got != `/movies/1/Movie.fr.srt {"language": "fr"},/movies/1/Movie.de.srt {"language": "de"}` {
		t.Fatalf("issues after upgrade = %q", got)
	}
}

func TestExistingFilesAwaitTranscodingAfterUpgrade(t *testing.T) {
	ctx := t.Context()
	pool := open(t, dbtest.NewUnmigrated(t))
	db := stdlib.OpenDB(*pool.Config().ConnConfig)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("migrations"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 27); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO quality_profiles (media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
		VALUES ('movie','HD',true,'[]','DVD',0,0,0,'hd');
		INSERT INTO movies (tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
		VALUES (1,'Movie','movie','','ja','en','/movies/Movie','released',1,now());
		INSERT INTO media_files (movie_id,path,size_bytes,modified_at,quality,quality_revision,media_info,added_at)
		VALUES (1,'/movies/Movie/Movie.mkv',1,now(),'Unknown',1,'{}',now())`); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if !scalar[bool](t, pool, `SELECT transcode_pending FROM media_files`) {
		t.Fatal("an existing file was decided before discovery ran")
	}
}

func TestSubtitleProviderUpgradeKeepsCredentialsAndCallHistory(t *testing.T) {
	ctx := t.Context()
	pool := open(t, dbtest.NewUnmigrated(t))
	db := stdlib.OpenDB(*pool.Config().ConnConfig)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("migrations"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 25); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO subtitle_providers (name,kind,enabled,priority,settings,secrets) VALUES
		('OpenSubtitles.com','opensubtitlescom',true,5,'{}',NULL),
		('Subvault','opensubtitlescom',true,9,'{"use_hash":true}','v1:old-sealed-value'),
		('Later','opensubtitlescom',true,9,'{}','v1:other-sealed-value'),
		('Lower precedence','opensubtitlescom',true,10,'{}','v1:other-sealed-value');
		INSERT INTO subtitle_provider_calls (subtitle_provider_id,occurred_at,kind,query,elapsed_ms) VALUES
		(1,now(),'test','',5),(2,now(),'test','',7);
		INSERT INTO issues (source,scope,subject,reason,params,first_seen_at) VALUES
		('subtitles.providers','provider/1','1','subtitle_provider_failing','{}',now()),
		('subtitles.providers','provider/2','2','subtitle_provider_failing','{}',now())`); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if got := scalar[int](t, pool, `SELECT count(*) FROM subtitle_providers`); got != 2 {
		t.Fatalf("providers = %d, want 2", got)
	}
	if !scalar[bool](t, pool, `SELECT id = 2 AND name = 'OpenSubtitles.com' AND enabled
		AND secrets = 'v1:old-sealed-value' AND settings = '{"use_hash":true}' FROM subtitle_providers WHERE kind = 'opensubtitlescom'`) {
		t.Fatal("OpenSubtitles.com did not preserve the credentialed account")
	}
	if !scalar[bool](t, pool, `SELECT name = 'Subvault' AND NOT enabled AND settings = '{}' AND secrets IS NULL
		FROM subtitle_providers WHERE kind = 'gestdown'`) {
		t.Fatal("Subvault was not seeded disabled with default settings")
	}
	if got := scalar[string](t, pool, `SELECT string_agg(subtitle_provider_id || ':' || elapsed_ms, ',') FROM subtitle_provider_calls`); got != "2:7" {
		t.Fatalf("retained call history = %q, want 2:7", got)
	}
	if got := scalar[string](t, pool, `SELECT string_agg(scope, ',') FROM issues`); got != "provider/2" {
		t.Fatalf("retained issue scopes = %q, want provider/2", got)
	}
	for _, tc := range []struct{ query, code string }{
		{`INSERT INTO subtitle_providers (name,kind,enabled,settings) VALUES ('Duplicate','gestdown',false,'{}')`, "23505"},
		{`UPDATE subtitle_providers SET enabled = true, secrets = NULL WHERE kind = 'opensubtitlescom'`, "23514"},
		{`UPDATE subtitle_providers SET secrets = 'v1:unsupported' WHERE kind = 'gestdown'`, "23514"},
	} {
		_, err := pool.Exec(ctx, tc.query)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != tc.code {
			t.Errorf("%s: got %v, want PostgreSQL error %s", tc.query, err, tc.code)
		}
	}
}

func TestSubtitleProviderUpgradeRenamesSwappedBuiltins(t *testing.T) {
	ctx := t.Context()
	pool := open(t, dbtest.NewUnmigrated(t))
	db := stdlib.OpenDB(*pool.Config().ConnConfig)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("migrations"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 25); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO subtitle_providers (name,kind,enabled,priority,settings) VALUES
		('OpenSubtitles.com','gestdown',true,1,'{}'),('Subvault','opensubtitlescom',true,2,'{}')`); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if !scalar[bool](t, pool, `SELECT name = 'OpenSubtitles.com' AND NOT enabled FROM subtitle_providers WHERE id = 2 AND kind = 'opensubtitlescom'`) {
		t.Fatal("OpenSubtitles.com was not renamed and disabled")
	}
	if !scalar[bool](t, pool, `SELECT name = 'Subvault' AND enabled FROM subtitle_providers WHERE id = 1 AND kind = 'gestdown'`) {
		t.Fatal("Subvault was not renamed or lost its enabled setting")
	}
}
