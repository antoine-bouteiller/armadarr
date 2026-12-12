package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
)

func TestDiscoverPreservesProviderOrderAndBadges(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	fixture := newRequestFixture(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.URL.String())
		mu.Unlock()
		switch r.URL.Path {
		case "/3/trending/all/week":
			_, _ = fmt.Fprint(w, `{"results":[{"media_type":"movie","id":693134,"title":"Dune: Deuxième partie","release_date":"2024-01-01","poster_path":"/dune"},{"media_type":"person","id":7},{"media_type":"tv","id":100088,"name":"The Last of Us"},{"media_type":"movie","id":696506,"title":"Mickey 17"}]}`)
		case "/3/movie/popular":
			_, _ = fmt.Fprint(w, `{"results":[{"id":696506},{"id":693134}]}`)
		case "/3/tv/popular":
			_, _ = fmt.Fprint(w, `{"results":[{"id":100088},{"id":95396}]}`)
		case "/3/movie/upcoming":
			_, _ = fmt.Fprint(w, `{"results":[{"id":30},{"id":696506}]}`)
		default:
			http.NotFound(w, r)
		}
	}, nil, nil)
	fixture.catalogMovie(693134)
	fixture.sql(`INSERT INTO settings VALUES ('library.languages','{"native":"en","foreign":"fr"}')`)
	fixture.sql(`INSERT INTO media_requests(requested_by,media_kind,tmdb_id,status,requested_at) VALUES('dev','movie',696506,'pending',now())`)
	client, _ := fixture.clients(true, anaLogin)
	res, err := client.ListDiscover(t.Context(), &pb.ListDiscoverRequest{})
	rows := res.GetRows()
	if err != nil || len(rows) != 4 {
		t.Fatalf("Discover = %v, %v", res, err)
	}
	types := []pb.DiscoverList{pb.DiscoverList_DISCOVER_LIST_TRENDING, pb.DiscoverList_DISCOVER_LIST_POPULAR_MOVIES, pb.DiscoverList_DISCOVER_LIST_POPULAR_SERIES, pb.DiscoverList_DISCOVER_LIST_UPCOMING_MOVIES}
	ids := [][]int32{{693134, 100088, 696506}, {696506, 693134}, {100088, 95396}, {30, 696506}}
	for index, row := range rows {
		if row.GetList() != types[index] || !slices.Equal(posterIDs(row.GetTitles()), ids[index]) {
			t.Fatalf("Discover row %d = %v", index, row)
		}
	}
	dune, mickey := rows[0].GetTitles()[0], rows[0].GetTitles()[2]
	if !dune.GetInLibrary() || dune.GetRequested() || dune.GetAvailability() != pb.LibraryAvailability_LIBRARY_AVAILABILITY_MISSING ||
		dune.GetName() != "Dune: Deuxième partie" || dune.GetYear() != 2024 || dune.GetPosterPath() != "/dune" || mickey.GetInLibrary() ||
		!mickey.GetRequested() || mickey.GetAvailability() != pb.LibraryAvailability_LIBRARY_AVAILABILITY_UNSPECIFIED {
		t.Fatalf("Discover badges and metadata = %v, %v", dune, mickey)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(calls, []string{"/3/trending/all/week?language=fr-FR&page=1", "/3/movie/popular?language=fr-FR&page=1", "/3/tv/popular?language=fr-FR&page=1", "/3/movie/upcoming?language=fr-FR&page=1"}) {
		t.Fatalf("provider calls = %v", calls)
	}
}

func posterIDs(titles []*pb.DiscoverTitle) []int32 {
	ids := make([]int32, 0, len(titles))
	for _, title := range titles {
		ids = append(ids, title.GetTmdbId())
	}
	return ids
}

func TestPublicTitleMetadataFailureKeepsProviderDetailsPrivate(t *testing.T) {
	const providerMessage = "upstream failure from http://tmdb.internal:8080/details"
	fixture := newRequestFixture(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, providerMessage, http.StatusServiceUnavailable)
	}, nil, nil)
	client, _ := fixture.clients(true, anaLogin)
	_, err := client.GetTitle(t.Context(), &pb.GetTitleRequest{Kind: libraryMovieKind, TmdbId: 693134})
	detail := rpcerror.Detail(err)
	if connect.CodeOf(err) != connect.CodeUnavailable || detail.GetReason() != "request_metadata_unavailable" || len(detail.GetParams()) != 0 || strings.Contains(err.Error(), "tmdb.internal") {
		t.Fatalf("GetTitle error = %v, detail = %v; want metadata unavailable without provider details", err, detail)
	}
}

func TestTitleDetailsLocalizeReleasesAndCreditsOnBothSurfaces(t *testing.T) {
	var calls atomic.Int32
	var withoutLocalRating atomic.Bool
	fixture := newRequestFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		query := r.URL.Query()
		if query.Get("language") != "fr-FR" || query.Get("include_video_language") != "fr,en" || len(query) != 3 {
			t.Errorf("unexpected detail query: %s", r.URL)
		}
		switch r.URL.Path {
		case "/3/movie/693134":
			if query.Get("append_to_response") != "credits,release_dates,external_ids,recommendations,similar,videos,translations" {
				t.Errorf("unexpected movie append fields: %s", r.URL)
			}
			writeRequestMovieDetails(t, w, withoutLocalRating.Load())
		case "/3/tv/95396":
			if query.Get("append_to_response") != "credits,aggregate_credits,content_ratings,external_ids,recommendations,similar,videos,translations" {
				t.Errorf("unexpected series append fields: %s", r.URL)
			}
			_, _ = fmt.Fprint(w, `{"name":"Severance","first_air_date":"2022-02-18","last_air_date":"2025-03-21","next_episode_to_air":{"air_date":"2027-01-01"},"status":"Returning Series","content_ratings":{"results":[{"iso_3166_1":"US","rating":"TV-MA"},{"iso_3166_1":"FR","rating":"16"}]},"networks":[{"name":"Apple TV+"}],"created_by":[{"id":12,"name":"Creator"}],"credits":{"cast":[{"name":"Regular Only"}],"crew":[{"id":12,"name":"Creator","job":"Writer"}]},"aggregate_credits":{"cast":[{"name":"Aggregate Only","roles":[{"character":"Devon"},{"character":"Scout"}],"order":1}]}}`)
		default:
			http.NotFound(w, r)
		}
	}, nil, nil)
	fixture.catalogMovie(693134)
	fixture.catalogSeries(95396)
	fixture.sql(`UPDATE movies SET overview = 'Catalog summary' WHERE tmdb_id = 693134`)
	fixture.sql(`INSERT INTO media_requests(requested_by,media_kind,tmdb_id,status,requested_at) VALUES('dev','movie',696506,'pending',now())`)
	var publicTitle *pb.TitleView
	var total int32
	for _, public := range []bool{true, false} {
		client, _ := fixture.clients(public, anaLogin)
		for _, fallback := range []bool{false, true} {
			withoutLocalRating.Store(fallback)
			res, err := client.GetTitle(t.Context(), &pb.GetTitleRequest{Kind: libraryMovieKind, TmdbId: 693134, Locale: "fr"})
			total++
			if err != nil || calls.Load() != total {
				t.Fatalf("GetTitle = %v, %v; provider calls = %d", res, err, calls.Load())
			}
			wantCert := "12"
			if fallback {
				wantCert = "PG-13"
			}
			checkDetailedMovie(t, res.GetTitle(), wantCert)
			if !fallback && public {
				publicTitle = res.GetTitle()
			} else if !fallback && !proto.Equal(publicTitle, res.GetTitle()) {
				t.Fatalf("same movie differs by surface: %v and %v", publicTitle, res.GetTitle())
			}
		}
		show, err := client.GetTitle(t.Context(), &pb.GetTitleRequest{Kind: requestSeries, TmdbId: 95396, Locale: "fr"})
		total++
		title := show.GetTitle()
		details := title.GetDetails()
		if err != nil || calls.Load() != total || title.GetCertification() != "16" || len(title.GetCast()) != 1 || title.GetCast()[0].GetName() != "Aggregate Only" ||
			title.GetCast()[0].GetCharacter() != "Devon / Scout" || len(title.GetCrew()) != 1 || !slices.Equal(title.GetCrew()[0].GetJobs(), []string{"Creator", "Writer"}) ||
			!slices.Equal(details.GetCompanies(), []string{"Apple TV+"}) || details.GetFirstAirDate() != "2022-02-18" || details.GetLastAirDate() != "2025-03-21" ||
			details.GetNextAirDate() != "2027-01-01" || details.GetStatus() != "Returning Series" || details.GetTvdbId() != 95396 {
			t.Fatalf("GetTitle series = %v, %v; calls=%d", show, err, calls.Load())
		}
	}
	fixture.sql(`INSERT INTO movie_overviews(movie_id,locale,overview) SELECT id,'fr','Résumé stocké' FROM movies WHERE tmdb_id = 693134`)
	client, _ := fixture.clients(true, anaLogin)
	res, err := client.GetTitle(t.Context(), &pb.GetTitleRequest{Kind: libraryMovieKind, TmdbId: 693134, Locale: "fr"})
	if err != nil || res.GetTitle().GetOverview() != "Résumé stocké" {
		t.Fatalf("stored locale overview: GetTitle = %v, %v", res, err)
	}
}

func writeRequestMovieDetails(t *testing.T, w http.ResponseWriter, withoutLocalRating bool) {
	t.Helper()
	rating := "12"
	if withoutLocalRating {
		rating = ""
	}
	var cast []map[string]any
	for order := 24; order >= 0; order-- {
		cast = append(cast, map[string]any{"name": fmt.Sprintf("Actor %02d", order), "order": order, "profile_path": "/actor", "character": "Fremen"})
	}
	encoded, err := json.Marshal(cast)
	if err != nil {
		t.Error(err)
		return
	}
	_, _ = fmt.Fprintf(w, `{"title":"Dune traduit","overview":"Résumé français","tagline":"Votre destinée","original_language":"ja","backdrop_path":"/backdrop","poster_path":"/dune","release_date":"2024-01-01","runtime":169,"vote_average":8.2,"vote_count":400,"status":"Released","revenue":700,"budget":200,"genres":[{"name":"Science-fiction"}],"production_companies":[{"name":"Studio"}],"production_countries":[{"iso_3166_1":"US"},{"iso_3166_1":"FR"}],"external_ids":{"imdb_id":"tt123"},
		"release_dates":{"results":[{"iso_3166_1":"FR","release_dates":[{"type":1,"release_date":"2024-02-10T00:00:00.000Z"},{"type":3,"certification":%q,"release_date":"2024-02-28T00:00:00.000Z"},{"type":3,"release_date":"2024-03-04T00:00:00.000Z"},{"type":5,"release_date":"2024-06-01T00:00:00.000Z"}]},{"iso_3166_1":"US","release_dates":[{"type":3,"certification":"PG-13","release_date":"2024-02-01T00:00:00.000Z"},{"type":4,"release_date":"2024-05-01T00:00:00.000Z"},{"type":5,"release_date":"2024-04-01T00:00:00.000Z"}]}]},
		"credits":{"cast":%s,"crew":[{"id":1,"name":"Frank","job":"Producer"},{"id":2,"name":"Denis","job":"Director"},{"id":2,"name":"Denis","job":"Screenplay"},{"id":2,"name":"Denis","job":"Director"}]},
		"videos":{"results":[{"site":"Vimeo","type":"Trailer","iso_639_1":"fr","key":"wrong-site","official":true},{"site":"YouTube","type":"Trailer","iso_639_1":"fr","key":"fr-unofficial"},{"site":"YouTube","type":"Teaser","iso_639_1":"en","key":"en-teaser","official":true},{"site":"YouTube","type":"Trailer","iso_639_1":"en","key":"en-official","official":true},{"site":"YouTube","type":"Trailer","iso_639_1":"en","key":"en-official-later","official":true}]},
		"recommendations":{"results":[{"media_type":"person","id":7},{"media_type":"movie","id":696506,"title":"Mickey 17"}]},"similar":{"results":[{"id":999,"title":"Similar film"}]}}`, rating, encoded)
}

func checkDetailedMovie(t *testing.T, title *pb.TitleView, cert string) {
	t.Helper()
	if title.GetCertification() != cert || title.GetTmdbId() != 693134 || title.GetKind() != libraryMovieKind || !title.GetInLibrary() ||
		title.GetName() != "Catalog Dune" || title.GetOriginalLanguage() != "en" || title.GetRuntimeMinutes() != 180 || title.GetRating() != 7.2 || title.GetVotes() != 104 ||
		title.GetOverview() != "Résumé français" || title.GetTagline() != "Votre destinée" || title.GetBackdropPath() != "/backdrop" || title.GetPosterPath() != "/dune" ||
		title.GetYear() != 2024 || !slices.Equal(title.GetGenres(), []string{"Science-fiction"}) || len(title.GetSeasons()) != 0 {
		t.Fatalf("movie header = %v", title)
	}
	crew := title.GetCrew()
	if len(crew) != 1 || crew[0].GetName() != "Denis" || !slices.Equal(crew[0].GetJobs(), []string{"Director", "Screenplay"}) {
		t.Fatalf("movie crew = %v", crew)
	}
	cast := title.GetCast()
	if len(cast) != 20 {
		t.Fatalf("movie cast length = %d", len(cast))
	}
	for order, member := range cast {
		if member.GetName() != fmt.Sprintf("Actor %02d", order) || member.GetCharacter() != "Fremen" || member.GetProfilePath() != "/actor" {
			t.Fatalf("movie cast[%d] = %v", order, member)
		}
	}
	details := title.GetDetails()
	dates := details.GetReleaseDates()
	if len(dates) != 3 || dates[0].GetType() != pb.TitleReleaseType_TITLE_RELEASE_TYPE_THEATRICAL || dates[0].GetDate() != "2024-02-28" ||
		dates[1].GetType() != pb.TitleReleaseType_TITLE_RELEASE_TYPE_DIGITAL || dates[1].GetDate() != "2024-05-01" ||
		dates[2].GetType() != pb.TitleReleaseType_TITLE_RELEASE_TYPE_PHYSICAL || dates[2].GetDate() != "2024-06-01" ||
		details.GetStatus() != "Released" || details.GetRevenue() != 700 || details.GetBudget() != 200 || details.GetImdbId() != "tt123" ||
		!slices.Equal(details.GetProductionCountries(), []string{"US", "FR"}) || !slices.Equal(details.GetCompanies(), []string{"Studio"}) || details.GetTrailerKey() != "en-official" {
		t.Fatalf("movie details = %v", details)
	}
	if !slices.Equal(posterIDs(title.GetRecommendations()), []int32{696506}) || !title.GetRecommendations()[0].GetRequested() ||
		!slices.Equal(posterIDs(title.GetSimilar()), []int32{999}) || title.GetSimilar()[0].GetKind() != libraryMovieKind {
		t.Fatalf("movie related = %v, %v", title.GetRecommendations(), title.GetSimilar())
	}
}

func TestTitleUsesOfficialTVDBSeasonsAndKeepsAdminPrivate(t *testing.T) {
	fixture := newRequestFixture(t, nil, nil, nil)
	fixture.placementDefaults()
	stored := fixture.catalogSeries(95396)
	fixture.sql(`INSERT INTO seasons VALUES ($1,1,true),($1,2,true)`, stored)
	public, publicAdmin := fixture.clients(true, anaLogin)
	private, privateAdmin := fixture.clients(false, bobLogin)
	seasonTwo := createForTest(t, public, requestSeries, 100088, 2)
	if seasonTwo.GetStatus() != pendingRequest {
		t.Fatalf("season two = %v", seasonTwo)
	}
	for _, client := range []armadarrv1connect.RequestServiceClient{public, private} {
		res, err := client.GetTitle(t.Context(), &pb.GetTitleRequest{Kind: requestSeries, TmdbId: 100088})
		seasons := res.GetTitle().GetSeasons()
		if err != nil || res.GetTitle().GetInLibrary() || !res.GetTitle().GetRequested() || len(seasons) != 2 ||
			seasons[0].GetNumber() != 1 || seasons[0].GetEpisodeCount() != 2 || seasons[0].GetNextAirDate() != "2099-12-31" || seasons[0].GetState() != pb.TitleSeasonState_TITLE_SEASON_STATE_NOT_WANTED ||
			seasons[1].GetNumber() != 2 || seasons[1].GetState() != pb.TitleSeasonState_TITLE_SEASON_STATE_REQUESTED {
			t.Fatalf("outside-catalog seasons = %v, %v", res, err)
		}
	}
	outside := &pb.GetPlacementRequest{Kind: requestSeries, TmdbId: 100088}
	_, err := publicAdmin.GetPlacement(t.Context(), outside)
	checkRequestCode(t, err, connect.CodeUnimplemented)
	res, err := privateAdmin.GetPlacement(t.Context(), outside)
	if err != nil || res.GetLibraryId() != 0 || res.GetDefaults().GetRootFolderId() != 3 || res.GetDefaults().GetQualityProfileId() != 2 {
		t.Fatalf("outside placement = %v, %v", res, err)
	}
	res, err = privateAdmin.GetPlacement(t.Context(), &pb.GetPlacementRequest{Kind: requestSeries, TmdbId: 95396})
	if err != nil || res.GetLibraryId() != stored || res.GetDefaults() != nil {
		t.Fatalf("catalog placement = %v, %v", res, err)
	}
}

func TestCreateApprovedRequestAddsOnlyTheUnairedCatalogSeason(t *testing.T) {
	adder := new(requestAdder)
	fixture := newRequestFixture(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("should not call TMDB when requesting a catalog series: %s", r.URL)
		http.NotFound(w, r)
	}, nil, adder)
	stored := fixture.catalogSeries(95396)
	fixture.sql(`INSERT INTO seasons VALUES ($1,1,true),($1,2,false)`, stored)
	fixture.sql(`INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview) VALUES($1,2,1,202,'Unaired','')`, stored)
	_, admin := fixture.clients(false, bobLogin)
	res, err := admin.CreateApprovedRequest(t.Context(), &pb.CreateApprovedRequestRequest{Kind: requestSeries, TmdbId: 95396, Seasons: []int32{2}})
	if err != nil || res.GetRequest().GetStatus() != approvedRequest || !res.GetRequest().GetInLibrary() || !slices.Equal(res.GetRequest().GetSeasons(), []int32{2}) {
		t.Fatalf("catalog season approved = %v, %v", res, err)
	}
	item := checkRequestState(t, admin, res.GetRequest().GetId(), approvedRequest, bobLogin, bobLogin)
	if !slices.Equal(item.GetSeasons(), []int32{2}) || item.GetName() != "Catalog show" || !item.GetInLibrary() {
		t.Fatalf("persisted catalog season request = %v", item)
	}
	adder.checkCall(t, 1, library.AddRequest{Kind: library.MediaSeries, TMDBID: 95396, QualityProfileID: 1, Seasons: []int{2}})
}

func TestTitleOutsideCatalogUsesMetadataLanguageForNameAndLocaleForOverview(t *testing.T) {
	fixture := newRequestFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("language") == "fr-FR" {
			_, _ = fmt.Fprint(w, `{"title":"Localized","original_language":"fr","overview":"French overview"}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"title":"English title","original_language":"fr","original_title":"Original","overview":"English overview","translations":{"translations":[
			{"iso_639_1":"fr","iso_3166_1":"FR","data":{"title":""}},
			{"iso_639_1":"fr","iso_3166_1":"CA","data":{"title":"Québec"}},
			{"iso_639_1":"fr","iso_3166_1":"FR","data":{"title":"France"}},
			{"iso_639_1":"es","iso_3166_1":"MX","data":{"title":"México"}},
			{"iso_639_1":"es","iso_3166_1":"AR","data":{"title":"Argentina"}}]}}`)
	}, nil, nil)
	client, _ := fixture.clients(true, anaLogin)
	for _, test := range []struct {
		name, native, foreign, locale, title, overview string
	}{
		{"matching locale", "fr", "es", "fr", "Localized", "French overview"},
		{"exact region", "fr", "es", "en", "France", "English overview"},
		{"first translation", "en", "es", "en", "México", "English overview"},
		{"original title", "en", "ja", "en", "Original", "English overview"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture.sql(`INSERT INTO settings VALUES ('library.languages',jsonb_build_object('native',$1::text,'foreign',$2::text))
				ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`, test.native, test.foreign)
			result, err := client.GetTitle(t.Context(), &pb.GetTitleRequest{Kind: libraryMovieKind, TmdbId: 696506, Locale: test.locale})
			title := result.GetTitle()
			if err != nil || title.GetName() != test.title || title.GetOverview() != test.overview || title.GetInLibrary() {
				t.Fatalf("title = %v, %v; want name=%q overview=%q outside the catalog", result, err, test.title, test.overview)
			}
		})
	}
}
