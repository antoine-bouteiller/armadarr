package plex

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pms "github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/plex"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func newDomain(t *testing.T, accountURL string) *Domain {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.New(t))
	must(t, err)
	t.Cleanup(pool.Close)
	cipher, err := secrets.New(make([]byte, 32))
	must(t, err)
	return New(pool, cipher, pms.New(accountURL, http.DefaultClient), http.DefaultClient)
}

func linked(url string) config {
	return config{ClientIdentifier: "client", AccountToken: "account", LinkedAt: time.Now().UTC(), Server: &serverConfig{MachineIdentifier: "first", URL: url, Token: "S"}, User: &userConfig{UUID: "owner"}}
}

func TestSelectionWaitsForAppliedWriteAndClearsIt(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	store := newDomain(t, "https://example.org").store
	first := linked("http://first")
	must(t, store.save(ctx, first))
	_, err := store.pool.Exec(ctx, `INSERT INTO quality_profiles (media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
 VALUES ('movie','HD',true,'[]','DVD',0,0,0,'hd');
 INSERT INTO movies (tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
 VALUES (1,'Movie','movie','','fr','en','/movies/Movie','released',1,now())`)
	must(t, err)
	second := linked("http://second")
	second.Server.MachineIdentifier = "second"
	saved := make(chan error, 1)
	err = store.apply(ctx, first, func(transaction pgx.Tx) error {
		if _, err := transaction.Exec(ctx, `INSERT INTO plex_items (movie_id,path,scanned_at) VALUES (1,'/movies/Movie',now())`); err != nil {
			return err
		}
		go func() { saved <- store.save(ctx, second) }()
		for {
			var blocked bool
			if err := store.pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname=current_database() AND $1=ANY(pg_blocking_pids(pid)))`, int64(transaction.Conn().PgConn().PID())).Scan(&blocked); err != nil {
				return err
			}
			if blocked {
				return nil
			}
			select {
			case err := <-saved:
				return errors.Join(errors.New("selection didn't wait for run write"), err)
			case <-time.After(time.Millisecond):
			}
		}
	})
	must(t, err)
	must(t, <-saved)
	var n int
	must(t, store.pool.QueryRow(ctx, `SELECT count(*) FROM plex_items`).Scan(&n))
	if n != 0 {
		t.Fatal("old row survived selection")
	}
}
