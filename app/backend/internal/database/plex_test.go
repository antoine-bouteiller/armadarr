package database_test

import (
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

// seedPlexTitles inserts movie 1 with file 1, and series 1 with file 2.
const seedPlexTitles = `INSERT INTO quality_profiles (media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
	VALUES ('movie','HD',true,'[]','DVD',0,0,0,'hd'),('series','HD',true,'[]','DVD',0,0,0,'hd');
	INSERT INTO movies (tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
	VALUES (1,'Movie','movie','','fr','en','/movies/Movie','released',1,now());
	INSERT INTO series (tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at)
	VALUES (2,2,'Show','show','','en','en','continuing','standard','/tv/Show',true,2,now());
	INSERT INTO media_files (movie_id,series_id,path,size_bytes,modified_at,quality,quality_revision,added_at) VALUES
	(1,NULL,'/movies/Movie/Movie.mkv',50,now(),'DVD',1,now()),
	(NULL,1,'/tv/Show/S01E01.mkv',60,now(),'DVD',1,now())`

func wantSQLState(t *testing.T, pool *pgxpool.Pool, query, code string) {
	t.Helper()
	_, err := pool.Exec(t.Context(), query)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != code {
		t.Errorf("%s: got %v, want SQLSTATE %s", query, err, code)
	}
}

func TestPlexUpgradeKeepsSealedLinkAndTitlesAndAddsTables(t *testing.T) {
	ctx := t.Context()
	pool := open(t, dbtest.NewUnmigrated(t))
	db := stdlib.OpenDB(*pool.Config().ConnConfig)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("migrations"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 28); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, seedPlexTitles+`;INSERT INTO settings VALUES ('plex.link', 'v1:sealed-link')`); err != nil {
		t.Fatal(err)
	}
	if scalar[bool](t, pool, `SELECT to_regclass('plex_items') IS NOT NULL OR to_regclass('plex_parts') IS NOT NULL`) {
		t.Fatal("plex tables exist before the plex migration")
	}

	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if got := scalar[string](t, pool, `SELECT value FROM settings WHERE key = 'plex.link'`); got != "v1:sealed-link" {
		t.Fatalf("plex.link after upgrade = %q", got)
	}
	if got := scalar[int](t, pool, `SELECT (SELECT count(*) FROM movies) + (SELECT count(*) FROM series) + (SELECT count(*) FROM media_files)`); got != 4 {
		t.Fatalf("titles and files after upgrade = %d, want 4", got)
	}
	if got := scalar[int](t, pool, `SELECT count(*) FROM plex_items`) + scalar[int](t, pool, `SELECT count(*) FROM plex_parts`); got != 0 {
		t.Fatalf("plex rows after upgrade = %d, want none", got)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO plex_items (movie_id, path, scanned_at) VALUES (1, '/movies/Movie', now());
		INSERT INTO plex_parts (media_file_id, path, size_bytes, modified_at, checked_at) VALUES (1, '/movies/Movie/Movie.mkv', 50, now(), now())`); err != nil {
		t.Fatalf("plex rows for an upgraded title: %v", err)
	}
	wantSQLState(t, pool, `UPDATE settings SET value = '{}' WHERE key = 'plex.link'`, "23514")
}

func TestPlexJobsAndIssueReasonsAreAccepted(t *testing.T) {
	pool := open(t, dbtest.New(t))
	for _, job := range []string{"plex.sync", "plex.verify"} {
		if _, err := pool.Exec(t.Context(), `INSERT INTO task_runs VALUES ($1::task_name, now(), now(), 0)`, job); err != nil {
			t.Errorf("task run %s: %v", job, err)
		}
	}
	for _, issue := range []struct{ source, reason string }{
		{"plex.sync", "plex_item_missing"},
		{"plex.sync", "plex_write_failed"},
		{"plex.sync", "plex_audio_missing"},
		{"plex.sync", "plex_unreachable"},
		{"plex.verify", "plex_unreachable"},
	} {
		if _, err := pool.Exec(t.Context(), `INSERT INTO issues (source, scope, subject, reason, first_seen_at)
			VALUES ($1::issue_source, $2::text, 'plex', $2::text::issue_reason, now())`, issue.source, issue.reason); err != nil {
			t.Errorf("issue %s %s: %v", issue.source, issue.reason, err)
		}
	}
}

func TestPlexTablesEnforceTheirRules(t *testing.T) {
	pool := open(t, dbtest.New(t))
	if _, err := pool.Exec(t.Context(), seedPlexTitles); err != nil {
		t.Fatal(err)
	}
	const item = `INSERT INTO plex_items (movie_id, series_id, path, scanned_at, checked_at, rating_key, language_override, refresh_pending) VALUES `
	const part = `INSERT INTO plex_parts (media_file_id, path, size_bytes, modified_at, part_id, audio_language, native_language, checked_at) VALUES `
	for _, tc := range []struct{ name, setup, bad, good, code string }{
		{"item owned by both", "", item + `(1, 1, '/p', now(), NULL, NULL, NULL, false)`, item + `(1, NULL, '/p', now(), NULL, NULL, NULL, false)`, "23514"},
		{"item owned by neither", "", item + `(NULL, NULL, '/p', now(), NULL, NULL, NULL, false)`, item + `(NULL, 1, '/p', now(), NULL, NULL, NULL, false)`, "23514"},
		{"second item for a movie", item + `(1, NULL, '/p', now(), NULL, NULL, NULL, false)`, item + `(1, NULL, '/q', now(), NULL, NULL, NULL, false)`, item + `(NULL, 1, '/q', now(), NULL, NULL, NULL, false)`, "23505"},
		{"second item for a series", item + `(NULL, 1, '/p', now(), NULL, NULL, NULL, false)`, item + `(NULL, 1, '/q', now(), NULL, NULL, NULL, false)`, item + `(1, NULL, '/q', now(), NULL, NULL, NULL, false)`, "23505"},
		{"item for a missing movie", "", item + `(99, NULL, '/p', now(), NULL, NULL, NULL, false)`, item + `(1, NULL, '/p', now(), NULL, NULL, NULL, false)`, "23503"},
		{"override without key", "", item + `(1, NULL, '/p', now(), now(), NULL, 'fr', false)`, item + `(1, NULL, '/p', now(), now(), '42', 'fr', false)`, "23514"},
		{"refresh owed without key", "", item + `(1, NULL, '/p', now(), now(), NULL, NULL, true)`, item + `(1, NULL, '/p', now(), now(), '42', NULL, true)`, "23514"},
		{"override outside the language set", "", item + `(1, NULL, '/p', now(), now(), '42', 'fra', false)`, item + `(1, NULL, '/p', now(), now(), '42', 'fr', false)`, "22P02"},
		{"part of a missing file", "", part + `(99, '/f', 1, now(), '7', NULL, NULL, now())`, part + `(1, '/f', 1, now(), '7', NULL, NULL, now())`, "23503"},
		{"second part for a file", part + `(1, '/f', 1, now(), '7', NULL, NULL, now())`, part + `(1, '/g', 1, now(), '8', NULL, NULL, now())`, part + `(2, '/g', 1, now(), '8', NULL, NULL, now())`, "23505"},
		{"audio without part id", "", part + `(1, '/f', 1, now(), NULL, 'fr', NULL, now())`, part + `(1, '/f', 1, now(), '7', 'fr', NULL, now())`, "23514"},
		{"native language without part id", "", part + `(1, '/f', 1, now(), NULL, NULL, 'fr', now())`, part + `(1, '/f', 1, now(), '7', NULL, 'fr', now())`, "23514"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := pool.Exec(t.Context(), `DELETE FROM plex_parts; DELETE FROM plex_items`); err != nil {
				t.Fatal(err)
			}
			if tc.setup != "" {
				if _, err := pool.Exec(t.Context(), tc.setup); err != nil {
					t.Fatal(err)
				}
			}
			wantSQLState(t, pool, tc.bad, tc.code)
			if _, err := pool.Exec(t.Context(), tc.good); err != nil {
				t.Errorf("corrected statement: %v", err)
			}
		})
	}
	t.Run("a part without part id keeps no rule", func(t *testing.T) {
		if _, err := pool.Exec(t.Context(), `DELETE FROM plex_parts`); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(t.Context(), part+`(1, '/f', 1, now(), NULL, NULL, NULL, now())`); err != nil {
			t.Fatal(err)
		}
	})
}

func TestPlexRowsFollowTheirTitleAndFile(t *testing.T) {
	pool := open(t, dbtest.New(t))
	exec := func(query string) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), query); err != nil {
			t.Fatal(err)
		}
	}
	count := func(table string, want int) {
		t.Helper()
		if got := scalar[int](t, pool, "SELECT count(*) FROM "+table); got != want {
			t.Fatalf("%s rows = %d, want %d", table, got, want)
		}
	}
	exec(seedPlexTitles + `;
		INSERT INTO plex_items (movie_id, series_id, path, scanned_at) VALUES (1, NULL, '/movies/Movie', now()), (NULL, 1, '/tv/Show', now());
		INSERT INTO plex_parts (media_file_id, path, size_bytes, modified_at, checked_at) VALUES
		(1, '/movies/Movie/Movie.mkv', 50, now(), now()), (2, '/tv/Show/S01E01.mkv', 60, now(), now())`)

	exec(`DELETE FROM media_files WHERE id = 1`)
	count("plex_parts", 1)
	count("plex_items", 2)
	exec(`DELETE FROM movies WHERE id = 1`)
	count("plex_items", 1)
	exec(`DELETE FROM series WHERE id = 1`)
	count("plex_items", 0)
	count("plex_parts", 0)
}
