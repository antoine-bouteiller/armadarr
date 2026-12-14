package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

func TestApprovalSearchReachesIndexerWithoutBlockingResponse(t *testing.T) {
	searched := make(chan string, 1)
	release := make(chan struct{})
	defer close(release)
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if query.Get("t") == "caps" {
			_, _ = fmt.Fprint(w, `<caps><searching><movie-search available="yes" supportedParams="tmdbid"/></searching></caps>`)
			return
		}
		searched <- query.Get("tmdbid")
		select {
		case <-r.Context().Done():
		case <-release:
			_, _ = fmt.Fprint(w, `<rss><channel/></rss>`)
		}
	}))
	t.Cleanup(feed.Close)
	metadata := httptest.NewServer(http.HandlerFunc(standardRequestMovies))
	t.Cleanup(metadata.Close)

	db := dbtest.New(t)
	pool, err := database.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(t.Context(), `INSERT INTO task_runs SELECT unnest(enum_range(NULL::task_name)),now()+interval '2 days',now()+interval '2 days',0;
		INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
		VALUES ('movie','Movies',false,'[]','',0,0,0,'movies');
		INSERT INTO settings VALUES ('library.add_defaults','{"movie":{"root_folder_id":1,"minimum_availability":"announced"}}')`); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO root_folders(media_kind,path) VALUES ('movie',$1)`, root); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO indexers(kind,name,enabled,rss,settings) VALUES ('torznab','Approval search',true,false,json_build_object('url',$1::text)::text)`, feed.URL); err != nil {
		t.Fatal(err)
	}
	app := startWithEnv(t, db, unavailableGuide, map[string]string{"TMDB_API_URL": metadata.URL + "/3"})
	waitHealthy(t, app.health, app.done)
	admin := armadarrv1connect.NewRequestAdminServiceClient(profileClient(app))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	res, err := admin.CreateApprovedRequest(ctx, &pb.CreateApprovedRequestRequest{Kind: libraryMovieKind, TmdbId: 696506})
	if err != nil || res.GetRequest().GetStatus() != approvedRequest {
		t.Fatalf("approval while the indexer is blocked = %v, %v", res, err)
	}
	cancel()
	select {
	case id := <-searched:
		if id != "696506" {
			t.Fatalf("indexer searched for TMDB ID %q, want 696506", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("approval did not trigger an indexer search")
	}
}
