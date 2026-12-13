package library_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing"
	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/library"
)

var overviewEpoch = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// overviewFixture seeds the catalog through SQL and reads it back through an actual RPC client.
type overviewFixture struct {
	api     armadarrv1connect.LibraryServiceClient
	profile func(kind string) int32
	movie   func(profile int32, tmdb int, title string, addedAt time.Time) int32
	series  func(profile int32, tmdb int, title string, addedAt time.Time, files, bare int) int32
}

func startOverview(t *testing.T) overviewFixture {
	t.Helper()
	ctx := t.Context()
	pool, err := database.Open(ctx, dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	api := library.New(core.New(core.NewStore(pool), core.Dependencies{}), grabbing.New(pool, nil, nil, nil, nil))
	server := connect.NewServer()
	api.Register(server)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	srv := httptest.NewServer(http.StripPrefix("/api", mux))
	t.Cleanup(srv.Close)
	queryID := func(query string, args ...any) int32 {
		t.Helper()
		var id int32
		if err := pool.QueryRow(ctx, query, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	return overviewFixture{
		api: armadarrv1connect.NewLibraryServiceClient(connect.NewClient(connecthttp.NewTransport(srv.Client(), srv.URL+"/api"))),
		profile: func(kind string) int32 {
			t.Helper()
			return queryID(`INSERT INTO quality_profiles
				(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
				VALUES ($1,$2,false,'[]','',0,0,0,$2) RETURNING id`, kind, kind)
		},
		movie: func(profile int32, tmdb int, title string, addedAt time.Time) int32 {
			t.Helper()
			return queryID(`INSERT INTO movies
				(tmdb_id,title,clean_title,year,poster_path,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
				VALUES ($1,$2::text,lower($2::text),2020,'/'||$2::text||'.jpg','','en','en','/movies/'||$2::text,'released',$3,$4) RETURNING id`,
				tmdb, title, profile, addedAt)
		},
		series: func(profile int32, tmdb int, title string, addedAt time.Time, files, bare int) int32 {
			t.Helper()
			id := queryID(`INSERT INTO series
				(tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at)
				VALUES ($1::integer,$1::integer,$2::text,lower($2::text),'','en','en','continuing','standard','/series/'||$2::text,true,$3,$4) RETURNING id`,
				tmdb, title, profile, addedAt)
			if _, err := pool.Exec(ctx, `INSERT INTO seasons (series_id,season_number,selected) VALUES ($1,1,true)`, id); err != nil {
				t.Fatal(err)
			}
			for number := 1; number <= files+bare; number++ {
				var fileID *int32
				if number <= files {
					f := queryID(`INSERT INTO media_files (series_id,path,size_bytes,modified_at,quality,quality_revision,added_at)
						VALUES ($1,$2,1,now(),'WEBDL-1080p',1,now()) RETURNING id`, id, fmt.Sprintf("/series/%s/e%d", title, number))
					fileID = &f
				}
				if _, err := pool.Exec(ctx, `INSERT INTO episodes (series_id,season_number,episode_number,tvdb_id,title,overview,media_file_id)
					VALUES ($1,1,$2,$3,'','',$4)`, id, number, int(id)*1000+number, fileID); err != nil {
					t.Fatal(err)
				}
			}
			return id
		},
	}
}

func TestGetLibraryOverviewCountsEpisodesWithFilesAndOrdersNewestFirst(t *testing.T) {
	fixture := startOverview(t)
	api := fixture.api
	ctx := t.Context()

	empty, err := api.GetLibraryOverview(ctx, &pb.GetLibraryOverviewRequest{})
	if err != nil || empty.GetMovieCount() != 0 || empty.GetSeriesCount() != 0 || empty.GetEpisodeCount() != 0 || len(empty.GetRecentlyAdded()) != 0 {
		t.Fatalf("empty catalog overview = %v, %v", empty, err)
	}

	movies, series := fixture.profile("movie"), fixture.profile("series")
	firstMovie := fixture.movie(movies, 1, "M1", overviewEpoch)
	secondMovie := fixture.movie(movies, 2, "M2", overviewEpoch.Add(time.Hour))
	newSeries := fixture.series(series, 3, "S1", overviewEpoch.Add(2*time.Hour), 3, 2)

	got, err := api.GetLibraryOverview(ctx, &pb.GetLibraryOverviewRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if got.GetMovieCount() != 2 || got.GetSeriesCount() != 1 || got.GetEpisodeCount() != 3 {
		t.Fatalf("counts = %d movies, %d series, %d episodes; want 2, 1, 3", got.GetMovieCount(), got.GetSeriesCount(), got.GetEpisodeCount())
	}
	type card struct {
		kind pb.LibraryMediaKind
		id   int32
	}
	want := []card{{pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_SERIES, newSeries}, {pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_MOVIE, secondMovie}, {pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_MOVIE, firstMovie}}
	var order []card
	for _, title := range got.GetRecentlyAdded() {
		order = append(order, card{title.GetKind(), title.GetId()})
	}
	if !slices.Equal(order, want) {
		t.Fatalf("recently added = %v, want %v", order, want)
	}
	m2Card := got.GetRecentlyAdded()[1]
	if m2Card.GetTitle() != "M2" || m2Card.GetTmdbId() != 2 || m2Card.GetYear() != 2020 || m2Card.GetPosterPath() != "/M2.jpg" || !m2Card.GetAddedAt().AsTime().Equal(overviewEpoch.Add(time.Hour)) {
		t.Fatalf("M2 card = %v", m2Card)
	}
	s1Card := got.GetRecentlyAdded()[0]
	if s1Card.GetTmdbId() != 3 || s1Card.GetYear() != 0 || s1Card.GetPosterPath() != "" {
		t.Fatalf("series with no year or poster = %v, want zero values", s1Card)
	}
}

func TestGetLibraryOverviewReturnsTheNewestTwelveTitles(t *testing.T) {
	fixture := startOverview(t)
	api := fixture.api
	movies, series := fixture.profile("movie"), fixture.profile("series")
	// Titles 0..12 alternate kinds; title 0 is the oldest.
	for i := range 13 {
		at, name := overviewEpoch.Add(time.Duration(i)*time.Minute), fmt.Sprintf("T%02d", i)
		if i%2 == 0 {
			fixture.movie(movies, 100+i, name, at)
		} else {
			fixture.series(series, 100+i, name, at, 0, 0)
		}
	}
	got, err := api.GetLibraryOverview(t.Context(), &pb.GetLibraryOverviewRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if got.GetMovieCount() != 7 || got.GetSeriesCount() != 6 {
		t.Fatalf("counts = %d movies, %d series; want 7, 6", got.GetMovieCount(), got.GetSeriesCount())
	}
	var titles []string
	for _, title := range got.GetRecentlyAdded() {
		titles = append(titles, title.GetTitle())
	}
	want := []string{"T12", "T11", "T10", "T09", "T08", "T07", "T06", "T05", "T04", "T03", "T02", "T01"}
	if !slices.Equal(titles, want) {
		t.Fatalf("recently added = %v, want %v", titles, want)
	}
}
