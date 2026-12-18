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
	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if got := scalar[string](t, pool, `SELECT string_agg(subject, ',' ORDER BY id) FROM issues`); got != "/movies/1.5/Movie.en.srt,/movies/1.5/Movie.en.srt" {
		t.Fatalf("subjects after upgrade = %q", got)
	}
}
