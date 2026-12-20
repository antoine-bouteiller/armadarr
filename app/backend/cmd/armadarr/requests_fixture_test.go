package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/requests"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tmdb"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tvdb"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/server"
	requestservice "github.com/antoine-bouteiller/armadarr/app/backend/internal/services/requests"
)

const (
	requestSeries   = pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_SERIES
	pendingRequest  = pb.RequestStatus_REQUEST_STATUS_PENDING
	approvedRequest = pb.RequestStatus_REQUEST_STATUS_APPROVED
	declinedRequest = pb.RequestStatus_REQUEST_STATUS_DECLINED
	anaLogin        = "ana@example.com"
	bobLogin        = "bob@github"
)

type requestFixture struct {
	t      *testing.T
	sql    func(string, ...any)
	row    func(string, ...any) interface{ Scan(...any) error }
	domain *requests.Requests
}

func newRequestFixture(t *testing.T, tmdbHandler, tvdbHandler http.HandlerFunc, adder requests.Adder) *requestFixture {
	t.Helper()
	return newRequestFixtureWithApproval(t, tmdbHandler, tvdbHandler, adder, nil)
}

func newRequestFixtureWithApproval(t *testing.T, tmdbHandler, tvdbHandler http.HandlerFunc, adder requests.Adder, onApproved func(library.MediaKind, int32, []int32)) *requestFixture {
	t.Helper()
	db := dbtest.New(t)
	pool, err := database.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if tmdbHandler == nil {
		tmdbHandler = standardRequestMovies
	}
	if tvdbHandler == nil {
		tvdbHandler = requestTVDBSeries
	}
	tmdbServer := httptest.NewServer(tmdbHandler)
	t.Cleanup(tmdbServer.Close)
	tvdbServer := httptest.NewServer(tvdbHandler)
	t.Cleanup(tvdbServer.Close)
	metadata := tmdb.New(tmdbServer.URL+"/3", "tmdb-token")
	episodes := library.NewTVDBEpisodeSource(tvdb.New(tvdbServer.URL+"/v4", "tvdb-key", ""))
	catalog := library.New(library.NewStore(pool), library.Dependencies{Metadata: library.NewTMDBMetadata(metadata), Episodes: episodes})
	if adder == nil {
		adder = catalog
	}
	return &requestFixture{
		t: t, domain: requests.New(pool, catalog, adder, metadata, episodes, nil, onApproved),
		sql: func(query string, args ...any) {
			t.Helper()
			if _, err := pool.Exec(t.Context(), query, args...); err != nil {
				t.Fatal(err)
			}
		},
		row: func(query string, args ...any) interface{ Scan(...any) error } {
			return pool.QueryRow(t.Context(), query, args...)
		},
	}
}

func (fixture *requestFixture) service(router *connect.Server) {
	requestservice.New(fixture.domain).Register(router)
}

type requestAddFunc func(context.Context, library.AddRequest) (int32, error)

func (add requestAddFunc) Add(ctx context.Context, req library.AddRequest) (int32, error) {
	return add(ctx, req)
}

type requestVerifier string

func (login requestVerifier) Verify(*http.Request) (string, error) { return string(login), nil }

func (fixture *requestFixture) clients(public bool, login string) (armadarrv1connect.RequestServiceClient, armadarrv1connect.RequestAdminServiceClient) {
	fsys := fstest.MapFS{}
	services := []server.Service{fixture.service}
	listener := server.Private
	if public {
		listener = server.Public
	}
	endpoint := httptest.NewServer(listener(fsys, requestVerifier(login), services))
	fixture.t.Cleanup(endpoint.Close)
	client := connect.NewClient(connecthttp.NewTransport(endpoint.Client(), endpoint.URL+"/api"))
	return armadarrv1connect.NewRequestServiceClient(client), armadarrv1connect.NewRequestAdminServiceClient(client)
}

func (fixture *requestFixture) catalogMovie(id int32) {
	fixture.t.Helper()
	fixture.sql(`INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
		VALUES('movie','Movies',false,'[]','',0,0,0,'movies') ON CONFLICT DO NOTHING`)
	fixture.sql(`INSERT INTO movies(tmdb_id,title,clean_title,year,overview,poster_path,runtime_minutes,tmdb_rating,tmdb_votes,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
		SELECT $1,'Catalog Dune','dune',2024,'Catalog overview','/catalog-poster',180,7.2,104,'en','en',format('/catalog/movie-%s',$1::integer),'announced',id,now()
		FROM quality_profiles WHERE media_kind='movie' ORDER BY id LIMIT 1`, id)
}

func (fixture *requestFixture) catalogSeries(id int32) int32 {
	fixture.t.Helper()
	fixture.sql(`INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
		VALUES('series','Shows',false,'[]','',0,0,0,'shows') ON CONFLICT DO NOTHING`)
	var libraryID int32
	if err := fixture.row(`INSERT INTO series(tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at)
		SELECT $1,$1,'Catalog show','show','Stored series overview','en','en','continuing','standard',format('/catalog/series-%s',$1::integer),true,id,now()
		FROM quality_profiles WHERE media_kind='series' ORDER BY id LIMIT 1 RETURNING series.id`, id).Scan(&libraryID); err != nil {
		fixture.t.Fatal(err)
	}
	return libraryID
}

func (fixture *requestFixture) placementDefaults() {
	fixture.t.Helper()
	fixture.sql(`INSERT INTO root_folders(media_kind,path) VALUES ('movie',$1),('movie',$2),('series',$3)`, fixture.t.TempDir(), fixture.t.TempDir(), fixture.t.TempDir())
	fixture.sql(`INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
		VALUES ('movie','Movies',false,'[]','',0,0,0,'movies'), ('series','Shows',false,'[]','',0,0,0,'shows'), ('movie','Alternative',false,'[]','',0,0,0,'other')`)
	fixture.sql(`INSERT INTO settings VALUES ('library.add_defaults','{"movie":{"root_folder_id":1,"quality_profile_id":1},"series":{"root_folder_id":3,"quality_profile_id":2}}')`)
}

func standardRequestMovies(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/3/movie/696506":
		_, _ = fmt.Fprint(w, `{"title":"Mickey 17","release_date":"2025-03-01","poster_path":"/mickey","original_language":"en"}`)
	case "/3/movie/693134":
		_, _ = fmt.Fprint(w, `{"title":"Dune: Part Two","release_date":"2024-02-01","poster_path":"/dune","original_language":"en"}`)
	case "/3/tv/100088":
		_, _ = fmt.Fprint(w, `{"name":"The Last of Us","first_air_date":"2023-01-15","poster_path":"/last-of-us","original_language":"en","number_of_seasons":3,"seasons":[{"season_number":1},{"season_number":2},{"season_number":3}],"external_ids":{"tvdb_id":900}}`)
	default:
		http.NotFound(w, r)
	}
}

func requestTVDBSeries(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/v4/login":
		_, _ = fmt.Fprint(w, `{"data":{"token":"session"}}`)
	case "/v4/series/900/extended":
		_, _ = fmt.Fprint(w, `{"data":{"seasons":[{"number":2,"type":{"type":"official"}},{"number":1,"type":{"type":"official"}},{"number":3,"type":{"type":"dvd"}}]}}`)
	case "/v4/series/900/episodes/official/eng", "/v4/series/900/episodes/official/fra":
		if r.URL.Query().Get("page") == "0" {
			_, _ = fmt.Fprint(w, `{"data":{"episodes":[{"id":501,"seasonNumber":1,"number":1,"aired":"2022-01-01"}]},"links":{"next":"?page=1"}}`)
		} else {
			_, _ = fmt.Fprint(w, `{"data":{"episodes":[{"id":502,"seasonNumber":1,"number":2,"aired":"2099-12-31"}]},"links":{"next":null}}`)
		}
	default:
		http.NotFound(w, r)
	}
}
