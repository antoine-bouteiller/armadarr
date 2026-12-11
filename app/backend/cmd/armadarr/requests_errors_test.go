package main

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
)

func TestRequestReadsMapProviderErrorsAndUseCatalogFallback(t *testing.T) {
	fixture := newRequestFixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/3/movie/404", "/3/person/404":
			http.NotFound(w, r)
		case "/3/person/1":
			_, _ = fmt.Fprint(w, `{"name":"No Credits"}`)
		case "/3/tv/1":
			_, _ = fmt.Fprint(w, `{"name":"Without TVDB","first_air_date":"2001-01-01"}`)
		case "/3/tv/2":
			_, _ = fmt.Fprint(w, `{"name":"With TVDB","external_ids":{"tvdb_id":123}}`)
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}, nil, nil)
	fixture.catalogMovie(693134)
	fixture.catalogSeries(95396)
	client, _ := fixture.clients(true, anaLogin)
	_, err := client.ListDiscover(t.Context(), &pb.ListDiscoverRequest{})
	checkRequestCode(t, err, connect.CodeUnavailable)
	_, err = client.SearchGlobal(t.Context(), &pb.SearchGlobalRequest{Query: "provider is down"})
	checkRequestCode(t, err, connect.CodeUnavailable)
	for _, test := range []struct {
		id   int32
		code connect.Code
	}{{0, connect.CodeNotFound}, {404, connect.CodeNotFound}, {503, connect.CodeUnavailable}} {
		_, err := client.ListPersonTitles(t.Context(), &pb.ListPersonTitlesRequest{PersonId: test.id})
		checkRequestCode(t, err, test.code)
	}
	if res, err := client.ListPersonTitles(t.Context(), &pb.ListPersonTitlesRequest{PersonId: 1}); err != nil || res.GetName() != "No Credits" || len(res.GetTitles()) != 0 {
		t.Fatalf("person with no credits = %v, %v", res, err)
	}
	for _, test := range []struct {
		input *pb.GetTitleRequest
		code  connect.Code
	}{
		{&pb.GetTitleRequest{Kind: libraryMovieKind, TmdbId: 404}, connect.CodeNotFound},
		{&pb.GetTitleRequest{Kind: libraryMovieKind, TmdbId: 503}, connect.CodeUnavailable},
		{&pb.GetTitleRequest{Kind: requestSeries, TmdbId: 2}, connect.CodeUnavailable},
		{&pb.GetTitleRequest{Kind: libraryMovieKind, TmdbId: 693134, Locale: "de"}, connect.CodeInvalidArgument},
		{&pb.GetTitleRequest{TmdbId: 693134}, connect.CodeInvalidArgument},
	} {
		_, err := client.GetTitle(t.Context(), test.input)
		checkRequestCode(t, err, test.code)
	}
	withoutTVDB, err := client.GetTitle(t.Context(), &pb.GetTitleRequest{Kind: requestSeries, TmdbId: 1})
	if err != nil || withoutTVDB.GetTitle().GetName() != "Without TVDB" || len(withoutTVDB.GetTitle().GetSeasons()) != 0 || withoutTVDB.GetTitle().GetDetails().GetTvdbId() != 0 {
		t.Fatalf("series without a TVDB link = %v, %v", withoutTVDB, err)
	}
	movie, err := client.GetTitle(t.Context(), &pb.GetTitleRequest{Kind: libraryMovieKind, TmdbId: 693134, Locale: "fr"})
	if err != nil || movie.GetTitle().GetName() != "Catalog Dune" || movie.GetTitle().GetOverview() != "Catalog overview" || movie.GetTitle().GetCrew() != nil || !movie.GetTitle().GetInLibrary() {
		t.Fatalf("movie catalog fallback = %v, %v", movie, err)
	}
}

func TestCreateValidatesTitleAndSeasonsBeforeAdding(t *testing.T) {
	adder := new(requestAdder)
	fixture := newRequestFixture(t, nil, nil, adder)
	fixture.catalogMovie(693134)
	stored := fixture.catalogSeries(95396)
	fixture.sql(`INSERT INTO seasons VALUES ($1,1,true),($1,2,false)`, stored)
	public, _ := fixture.clients(true, anaLogin)
	_, admin := fixture.clients(false, bobLogin)
	for _, test := range []struct {
		kind    pb.LibraryMediaKind
		id      int32
		seasons []int32
		code    connect.Code
	}{
		{requestSeries, 100088, nil, connect.CodeInvalidArgument},
		{libraryMovieKind, 696506, []int32{1}, connect.CodeInvalidArgument},
		{libraryMovieKind, 19, nil, connect.CodeNotFound},
		{libraryMovieKind, 0, nil, connect.CodeNotFound},
		{requestSeries, 100088, []int32{3}, connect.CodeNotFound},
		{requestSeries, 95396, []int32{-1}, connect.CodeNotFound},
		{requestSeries, 95396, []int32{1, 2}, connect.CodeAlreadyExists},
		{libraryMovieKind, 693134, nil, connect.CodeAlreadyExists},
	} {
		_, err := public.CreateRequest(t.Context(), &pb.CreateRequestRequest{Kind: test.kind, TmdbId: test.id, Seasons: test.seasons})
		checkRequestCode(t, err, test.code)
		_, err = admin.CreateApprovedRequest(t.Context(), &pb.CreateApprovedRequestRequest{Kind: test.kind, TmdbId: test.id, Seasons: test.seasons})
		checkRequestCode(t, err, test.code)
	}
	if res, err := admin.ListRequests(t.Context(), &pb.ListRequestsRequest{}); err != nil || len(res.GetRequests()) != 0 || adder.callCount() != 0 {
		t.Fatalf("invalid creates persisted data or called Add: %v, %v; calls=%d", res, err, adder.callCount())
	}
}

func TestRequestDecisionErrorsAreStableAndDoNotLeakPrivatePaths(t *testing.T) {
	adder := new(requestAdder)
	fixture := newRequestFixture(t, nil, nil, adder)
	public, _ := fixture.clients(true, anaLogin)
	_, admin := fixture.clients(false, bobLogin)
	_, err := admin.ApproveRequest(t.Context(), &pb.ApproveRequestRequest{Id: 404})
	checkRequestCode(t, err, connect.CodeNotFound)
	_, err = admin.DeclineRequest(t.Context(), &pb.DeclineRequestRequest{Id: 404})
	checkRequestCode(t, err, connect.CodeNotFound)
	_, err = public.WithdrawRequest(t.Context(), &pb.WithdrawRequestRequest{Id: 404})
	checkRequestCode(t, err, connect.CodeNotFound)
	_, err = admin.UpdateUser(t.Context(), &pb.UpdateUserRequest{Id: 404})
	checkRequestCode(t, err, connect.CodeNotFound)
	_, err = admin.UpdateRequestDefaults(t.Context(), &pb.UpdateRequestDefaultsRequest{})
	checkRequestCode(t, err, connect.CodeInvalidArgument)
	_, err = admin.GetPlacement(t.Context(), &pb.GetPlacementRequest{})
	checkRequestCode(t, err, connect.CodeInvalidArgument)

	pending := createForTest(t, public, requestSeries, 100088, 1)
	const privatePath = "/private/folder"
	checkAddError := func(err error, code connect.Code) {
		t.Helper()
		checkRequestCode(t, err, code)
		if strings.Contains(err.Error(), privatePath) {
			t.Fatalf("request error leaked a library path: %v", err)
		}
	}
	for _, test := range []struct {
		err  error
		code connect.Code
	}{
		{library.ErrNotFound, connect.CodeNotFound},
		{fmt.Errorf("%w: %w", library.ErrFailedPrecondition, library.ErrNoTVDBID), connect.CodeFailedPrecondition},
		{fmt.Errorf("%w: %w", library.ErrFailedPrecondition, library.ErrTVDBIDInUse), connect.CodeFailedPrecondition},
		{library.ErrRootUnavailable, connect.CodeInternal},
	} {
		adder.setFailure(fmt.Errorf("%s: %w", privatePath, test.err))
		_, err := admin.ApproveRequest(t.Context(), &pb.ApproveRequestRequest{Id: pending.GetId()})
		checkAddError(err, test.code)
	}
	checkRequestState(t, admin, pending.GetId(), pendingRequest, anaLogin, "")
	if _, err := admin.DeclineRequest(t.Context(), &pb.DeclineRequestRequest{Id: pending.GetId()}); err != nil {
		t.Fatal(err)
	}
	_, err = admin.DeclineRequest(t.Context(), &pb.DeclineRequestRequest{Id: pending.GetId()})
	checkRequestCode(t, err, connect.CodeFailedPrecondition)
	_, err = public.WithdrawRequest(t.Context(), &pb.WithdrawRequestRequest{Id: pending.GetId()})
	checkRequestCode(t, err, connect.CodeFailedPrecondition)

	if _, err := admin.UpdateRequestDefaults(t.Context(), &pb.UpdateRequestDefaultsRequest{Defaults: &pb.RequestDefaults{AutoApprove: true}}); err != nil {
		t.Fatal(err)
	}
	newUser, _ := fixture.clients(true, "new@example.com")
	adder.setFailure(fmt.Errorf("folder already exists: %s: %w", privatePath, library.ErrAlreadyExists))
	_, err = newUser.CreateRequest(t.Context(), &pb.CreateRequestRequest{Kind: libraryMovieKind, TmdbId: 696506})
	checkAddError(err, connect.CodeAlreadyExists)
	if users, err := admin.ListUsers(t.Context(), &pb.ListUsersRequest{}); err != nil || len(users.GetUsers()) != 1 || users.GetUsers()[0].GetEmail() != anaLogin {
		t.Fatalf("failed Add created an account: %v, %v", users, err)
	}
}

func TestRequestListingFetchesOutsideMetadataOncePerTitle(t *testing.T) {
	var calls atomic.Int32
	fixture := newRequestFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if query := r.URL.Query(); query.Get("language") != "en-US" || len(query) != 1 {
			t.Errorf("request list details query = %s", r.URL)
		}
		standardRequestMovies(w, r)
	}, nil, nil)
	fixture.catalogMovie(693134)
	fixture.sql(`INSERT INTO media_requests(requested_by,media_kind,tmdb_id,status,requested_at,decided_at) VALUES
		('bob@github','movie',696506,'declined','2024-01-01','2024-01-02'),
		('bob@github','movie',696506,'pending','2024-02-01',NULL),
		('bob@github','movie',693134,'approved','2024-03-01','2024-03-01')`)
	_, admin := fixture.clients(false, bobLogin)
	result, err := admin.ListRequests(t.Context(), &pb.ListRequestsRequest{})
	items := result.GetRequests()
	if err != nil || calls.Load() != 1 || len(items) != 3 {
		t.Fatalf("request list = %v, %v; provider calls=%d", result, err, calls.Load())
	}
	titles := []string{items[0].GetRequest().GetName(), items[1].GetRequest().GetName(), items[2].GetRequest().GetName()}
	if !slices.Equal(titles, []string{"Catalog Dune", "Mickey 17", "Mickey 17"}) || !items[0].GetRequest().GetInLibrary() ||
		items[1].GetRequest().GetInLibrary() || items[1].GetRequest().GetPosterPath() != "/mickey" || items[2].GetRequest().GetYear() != 2025 {
		t.Fatalf("request title metadata = %v", items)
	}
}

func TestRequestListingKeepsRowsAndStopsEnrichmentAfterProviderFailure(t *testing.T) {
	const titleCount = 8
	var calls atomic.Int32
	var once sync.Once
	peer := make(chan struct{})
	gate, cancel := context.WithCancel(t.Context())
	defer cancel()
	fixture := newRequestFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/3/movie/8" {
			select {
			case <-peer:
			case <-gate.Done():
			}
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		once.Do(func() { close(peer) })
		select {
		case <-r.Context().Done():
		case <-gate.Done():
		}
		_, _ = fmt.Fprint(w, `{"title":"Available title"}`)
	}, nil, nil)
	fixture.sql(`INSERT INTO media_requests(requested_by,media_kind,tmdb_id,status,requested_at)
		SELECT 'bob@github','movie',n,'pending',now() + n * interval '1 second' FROM generate_series(1,$1) n`, titleCount)
	private, _ := fixture.clients(false, bobLogin)
	timer := time.AfterFunc(3*time.Second, cancel)
	defer timer.Stop()
	list, err := private.ListMyRequests(t.Context(), &pb.ListMyRequestsRequest{})
	items := list.GetRequests()
	if err != nil || len(items) != titleCount {
		t.Fatalf("history during provider failure = %v, %v", list, err)
	}
	for i, item := range items {
		if item.GetId() == 0 || item.GetKind() != libraryMovieKind || item.GetTmdbId() != int32(titleCount-i) || item.GetStatus() != pendingRequest {
			t.Fatalf("request %d during provider failure = %v", i, item)
		}
	}
	if items[0].GetName() != "" || items[titleCount-1].GetName() != "" || calls.Load() < 2 || calls.Load() > 4 {
		t.Fatalf("enrichment did not stop after the failure: first=%v, last=%v, calls=%d", items[0], items[titleCount-1], calls.Load())
	}
}
