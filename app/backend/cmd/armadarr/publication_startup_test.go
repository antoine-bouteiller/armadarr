package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

func TestStartupDiscardsUnfinishedStagingBeforeServing(t *testing.T) {
	db := dbtest.New(t)
	pool, err := database.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	catalog := library.New(library.NewStore(pool), library.Dependencies{})
	root, err := catalog.AddRootFolder(t.Context(), library.MediaMovie, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root.Path, "Film")
	if err = os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(t.Context(), `WITH profile AS (INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id) VALUES('movie','Movies',false,'[]','',0,0,0,'movies') RETURNING id) INSERT INTO movies(tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at) SELECT 1,'Film','film','','en','en',$1,'released',id,now() FROM profile`, dir)
	if err != nil {
		t.Fatal(err)
	}
	operation, err := catalog.BeginPublication(t.Context(), root.ID, "Film")
	if err != nil {
		t.Fatal(err)
	}
	stage := operation.Stage().Name()
	if err := operation.Stage().WriteFile("unfinished.mp4", []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := operation.Stage().Close(); err != nil {
		t.Fatal(err)
	}
	// Hold the row recovery needs, so the listener check cannot race startup.
	holder, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(t.Context()) }()
	if _, err = holder.Exec(t.Context(), `SELECT id FROM file_publications FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	holderPID := holder.Conn().PgConn().PID()
	app := start(t, db)
	eventually(t, app.done, "recovery to wait on the staging row", func() bool {
		var blocked bool
		err := pool.QueryRow(t.Context(), `SELECT EXISTS(SELECT FROM pg_stat_activity WHERE datname=current_database() AND $1=ANY(pg_blocking_pids(pid)))`, holderPID).Scan(&blocked)
		if err != nil {
			t.Fatal(err)
		}
		return blocked
	})
	app.assertNotServing(t)
	if err := holder.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitHealthy(t, app.health, app.done)
	if _, err = os.Stat(stage); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging visible after startup: %v", err)
	}
	var rows int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM file_publications`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("journal after startup: rows=%d, err=%v", rows, err)
	}
}
