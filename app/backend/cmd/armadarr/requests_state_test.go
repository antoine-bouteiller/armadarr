package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"sync"
	"testing"
	"testing/fstest"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/server"
)

type requestAdder struct {
	mu      sync.Mutex
	calls   []library.AddRequest
	failure error
}

func (adder *requestAdder) Add(_ context.Context, req library.AddRequest) (int32, error) {
	adder.mu.Lock()
	defer adder.mu.Unlock()
	adder.calls = append(adder.calls, req)
	return 0, adder.failure
}

func (adder *requestAdder) setFailure(err error) {
	adder.mu.Lock()
	defer adder.mu.Unlock()
	adder.failure = err
}

func (adder *requestAdder) callCount() int {
	adder.mu.Lock()
	defer adder.mu.Unlock()
	return len(adder.calls)
}

func (adder *requestAdder) checkCall(t *testing.T, count int, want library.AddRequest) {
	t.Helper()
	adder.mu.Lock()
	defer adder.mu.Unlock()
	if len(adder.calls) != count || !reflect.DeepEqual(adder.calls[count-1], want) {
		t.Fatalf("Add calls = %+v; want %d calls ending with %+v", adder.calls, count, want)
	}
}

func createForTest(t *testing.T, client armadarrv1connect.RequestServiceClient, kind pb.LibraryMediaKind, tmdbID int32, seasons ...int32) *pb.MediaRequest {
	t.Helper()
	res, err := client.CreateRequest(t.Context(), &pb.CreateRequestRequest{Kind: kind, TmdbId: tmdbID, Seasons: seasons})
	if err != nil || res.GetRequest().GetId() == 0 {
		t.Fatalf("CreateRequest = %v, %v", res, err)
	}
	return res.GetRequest()
}

func checkRequestCode(t *testing.T, err error, code connect.Code) {
	t.Helper()
	if connect.CodeOf(err) != code {
		t.Fatalf("error = %v, want %s", err, code)
	}
}

func checkRequestState(t *testing.T, admin armadarrv1connect.RequestAdminServiceClient, id int32, status pb.RequestStatus, requester, decider string) *pb.MediaRequest {
	t.Helper()
	res, err := admin.ListRequests(t.Context(), &pb.ListRequestsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range res.GetRequests() {
		stored := item.GetRequest()
		if stored.GetId() != id {
			continue
		}
		if stored.GetStatus() != status || item.GetRequester() != requester || item.GetDecidedBy() != decider || !stored.GetRequestedAt().IsValid() ||
			(status == pendingRequest) != (stored.GetDecidedAt() == nil) {
			t.Fatalf("request %d = %v, want status=%v requester=%q decider=%q", id, item, status, requester, decider)
		}
		return stored
	}
	t.Fatalf("missing request %d in %v", id, res)
	return nil
}

type requestAddFunc func(context.Context, library.AddRequest) (int32, error)

func (add requestAddFunc) Add(ctx context.Context, req library.AddRequest) (int32, error) {
	return add(ctx, req)
}

type requestHTTPDoer func(*http.Request) (*http.Response, error)

func (do requestHTTPDoer) Do(req *http.Request) (*http.Response, error) { return do(req) }

func TestRequestDecisionPersistsAfterAddCancelsContext(t *testing.T) {
	for _, approveExisting := range []bool{false, true} {
		name := "CreateApprovedRequest"
		if approveExisting {
			name = "ApproveRequest"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			fixture := newRequestFixture(t, nil, nil, requestAddFunc(func(context.Context, library.AddRequest) (int32, error) {
				cancel()
				return 1, nil
			}))
			fixture.placementDefaults()
			const login = "Admin@Example.com"
			private := server.Private(fstest.MapFS{}, requestVerifier(login), []server.Service{fixture.service})
			transport := connecthttp.NewTransport(requestHTTPDoer(func(req *http.Request) (*http.Response, error) {
				out := httptest.NewRecorder()
				private.ServeHTTP(out, req)
				return out.Result(), nil
			}), "http://armadarr.test/api")
			admin := armadarrv1connect.NewRequestAdminServiceClient(connect.NewClient(transport))
			public, _ := fixture.clients(true, anaLogin)
			var submitErr error
			requester := "admin@example.com"
			if approveExisting {
				pending := createForTest(t, public, libraryMovieKind, 696506)
				requester = anaLogin
				_, submitErr = admin.ApproveRequest(ctx, &pb.ApproveRequestRequest{Id: pending.GetId()})
			} else {
				_, submitErr = admin.CreateApprovedRequest(ctx, &pb.CreateApprovedRequestRequest{Kind: libraryMovieKind, TmdbId: 696506})
			}
			if ctx.Err() != context.Canceled {
				t.Fatalf("Add did not cancel the caller context: %v", submitErr)
			}
			_, reader := fixture.clients(false, login)
			list, err := reader.ListRequests(t.Context(), &pb.ListRequestsRequest{})
			if err != nil || len(list.GetRequests()) != 1 {
				t.Fatalf("requests after canceled %s = %v, %v (submit: %v)", name, list, err, submitErr)
			}
			item := list.GetRequests()[0]
			if item.GetRequest().GetStatus() != approvedRequest || item.GetRequest().GetTmdbId() != 696506 ||
				item.GetRequester() != requester || item.GetDecidedBy() != login {
				t.Fatalf("request after canceled %s = %v (submit: %v)", name, item, submitErr)
			}
		})
	}
}

func TestRequestApprovalDeclineAndConcurrency(t *testing.T) {
	adder := new(requestAdder)
	fixture := newRequestFixture(t, nil, nil, adder)
	fixture.placementDefaults()
	ana, _ := fixture.clients(true, anaLogin)
	bob, admin := fixture.clients(false, bobLogin)
	const mixedCase = "Ana@Example.com"
	_, anaAdmin := fixture.clients(false, mixedCase)

	movie := createForTest(t, ana, libraryMovieKind, 696506)
	if movie.GetStatus() != pendingRequest || adder.callCount() != 0 {
		t.Fatalf("public submission = %v; Add calls = %d", movie, adder.callCount())
	}
	var anaID, requesterID int32
	if err := fixture.row(`SELECT u.id,r.user_id FROM users u JOIN media_requests r ON r.id=$1 WHERE u.email=$2 AND u.username=$2`, movie.GetId(), anaLogin).Scan(&anaID, &requesterID); err != nil || anaID == 0 || requesterID != anaID {
		t.Fatalf("pending requester user_id = %d, Ana = %d, err=%v", requesterID, anaID, err)
	}
	_, err := bob.CreateRequest(t.Context(), &pb.CreateRequestRequest{Kind: libraryMovieKind, TmdbId: 696506})
	checkRequestCode(t, err, connect.CodeAlreadyExists)
	approved, err := anaAdmin.CreateApprovedRequest(t.Context(), &pb.CreateApprovedRequestRequest{Kind: libraryMovieKind, TmdbId: 693134, RootFolderId: 2})
	if err != nil || approved.GetRequest().GetStatus() != approvedRequest {
		t.Fatalf("admin submission = %v, %v", approved, err)
	}
	checkRequestState(t, admin, approved.GetRequest().GetId(), approvedRequest, anaLogin, mixedCase)
	if err := fixture.row(`SELECT user_id FROM media_requests WHERE id=$1`, approved.GetRequest().GetId()).Scan(&requesterID); err != nil || requesterID != anaID {
		t.Fatalf("approved requester user_id = %d, Ana = %d, err=%v", requesterID, anaID, err)
	}
	adder.checkCall(t, 1, library.AddRequest{Kind: library.MediaMovie, TMDBID: 693134, RootFolderID: 2, QualityProfileID: 1, Seasons: []int{}})

	approval := &pb.ApproveRequestRequest{Id: movie.GetId(), QualityProfileId: 3}
	if _, err := admin.ApproveRequest(t.Context(), approval); err != nil {
		t.Fatal(err)
	}
	checkRequestState(t, admin, movie.GetId(), approvedRequest, anaLogin, bobLogin)
	adder.checkCall(t, 2, library.AddRequest{Kind: library.MediaMovie, TMDBID: 696506, RootFolderID: 1, QualityProfileID: 3, Seasons: []int{}})
	_, err = admin.ApproveRequest(t.Context(), approval)
	checkRequestCode(t, err, connect.CodeFailedPrecondition)

	adder.setFailure(&library.MetadataError{Provider: "tmdb", Err: context.DeadlineExceeded})
	_, err = admin.CreateApprovedRequest(t.Context(), &pb.CreateApprovedRequestRequest{Kind: requestSeries, TmdbId: 100088, Seasons: []int32{1}})
	checkRequestCode(t, err, connect.CodeUnavailable)
	var stored int
	if err := fixture.row(`SELECT count(*) FROM media_requests WHERE tmdb_id=100088`).Scan(&stored); err != nil || stored != 0 {
		t.Fatalf("failed Add stored %d requests: %v", stored, err)
	}
	adder.checkCall(t, 3, library.AddRequest{Kind: library.MediaSeries, TMDBID: 100088, RootFolderID: 3, QualityProfileID: 2, Seasons: []int{1}})
	adder.setFailure(nil)

	start := make(chan struct{})
	type response struct {
		item *pb.MediaRequest
		err  error
	}
	results := make(chan response, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			<-start
			res, err := ana.CreateRequest(t.Context(), &pb.CreateRequestRequest{Kind: requestSeries, TmdbId: 100088, Seasons: []int32{1}})
			results <- response{res.GetRequest(), err}
		})
	}
	close(start)
	wg.Wait()
	close(results)
	var concurrentID int32
	for result := range results {
		switch {
		case result.err != nil:
			checkRequestCode(t, result.err, connect.CodeAlreadyExists)
		case concurrentID != 0 || result.item.GetStatus() != pendingRequest || !slices.Equal(result.item.GetSeasons(), []int32{1}):
			t.Fatalf("unexpected concurrent request: %v (previous id %d)", result.item, concurrentID)
		default:
			concurrentID = result.item.GetId()
		}
	}
	if err := fixture.row(`SELECT count(*) FROM media_requests WHERE tmdb_id=100088`).Scan(&stored); err != nil || stored != 1 || concurrentID == 0 {
		t.Fatalf("concurrent requests stored %d, id %d, err=%v", stored, concurrentID, err)
	}
	if _, err := admin.DeclineRequest(t.Context(), &pb.DeclineRequestRequest{Id: concurrentID}); err != nil {
		t.Fatal(err)
	}
	checkRequestState(t, admin, concurrentID, declinedRequest, anaLogin, bobLogin)
	resubmitted := createForTest(t, ana, requestSeries, 100088, 1)
	if resubmitted.GetId() == concurrentID || resubmitted.GetStatus() != pendingRequest {
		t.Fatalf("resubmission = %v", resubmitted)
	}
	if _, err := admin.UpdateUser(t.Context(), &pb.UpdateUserRequest{Id: anaID, AutoApprove: true}); err != nil {
		t.Fatal(err)
	}
	seasonTwo := createForTest(t, ana, requestSeries, 100088, 2)
	checkRequestState(t, admin, seasonTwo.GetId(), approvedRequest, anaLogin, "")
	var nullDecision bool
	if err := fixture.row(`SELECT decided_by IS NULL FROM media_requests WHERE id=$1`, seasonTwo.GetId()).Scan(&nullDecision); err != nil || !nullDecision {
		t.Fatalf("auto-approved decided_by is NULL = %v, %v", nullDecision, err)
	}
	adder.checkCall(t, 4, library.AddRequest{Kind: library.MediaSeries, TMDBID: 100088, RootFolderID: 3, QualityProfileID: 2, Seasons: []int{2}})

	adder.setFailure(&library.MetadataError{Provider: "tvdb", Err: context.DeadlineExceeded})
	_, err = admin.ApproveRequest(t.Context(), &pb.ApproveRequestRequest{Id: resubmitted.GetId()})
	checkRequestCode(t, err, connect.CodeUnavailable)
	checkRequestState(t, admin, resubmitted.GetId(), pendingRequest, anaLogin, "")
	adder.checkCall(t, 5, library.AddRequest{Kind: library.MediaSeries, TMDBID: 100088, RootFolderID: 3, QualityProfileID: 2, Seasons: []int{1}})
}

func TestPublicRequestHistoryAndWithdrawalAreOwnerScoped(t *testing.T) {
	fixture := newRequestFixture(t, nil, nil, nil)
	ana, _ := fixture.clients(true, anaLogin)
	bob, _ := fixture.clients(true, "bob@example.com")
	mickey := createForTest(t, ana, libraryMovieKind, 696506)
	bobMovie := createForTest(t, bob, libraryMovieKind, 693134)
	show := createForTest(t, ana, requestSeries, 100088, 2)
	mine, err := ana.ListMyRequests(t.Context(), &pb.ListMyRequestsRequest{})
	if err != nil || len(mine.GetRequests()) != 2 || mine.GetRequests()[0].GetId() != show.GetId() || mine.GetRequests()[1].GetId() != mickey.GetId() {
		t.Fatalf("Ana's history = %v, %v", mine, err)
	}
	_, err = ana.WithdrawRequest(t.Context(), &pb.WithdrawRequestRequest{Id: bobMovie.GetId()})
	checkRequestCode(t, err, connect.CodeNotFound)
	if _, err := ana.WithdrawRequest(t.Context(), &pb.WithdrawRequestRequest{Id: mickey.GetId()}); err != nil {
		t.Fatal(err)
	}
	resubmitted := createForTest(t, ana, libraryMovieKind, 696506)
	if resubmitted.GetId() == mickey.GetId() || resubmitted.GetStatus() != pendingRequest {
		t.Fatalf("resubmission = %v", resubmitted)
	}
}

func TestRequestDefaultsAndLaterUserChangesDoNotRewriteHistory(t *testing.T) {
	adder := new(requestAdder)
	fixture := newRequestFixture(t, nil, nil, adder)
	fixture.placementDefaults()
	_, admin := fixture.clients(false, bobLogin)
	carl, _ := fixture.clients(true, "carl@example.com")
	defaults, err := admin.GetRequestDefaults(t.Context(), &pb.GetRequestDefaultsRequest{})
	if err != nil || defaults.GetDefaults() == nil || defaults.GetDefaults().GetAutoApprove() {
		t.Fatalf("initial defaults = %v, %v", defaults, err)
	}
	if _, err := carl.ListMyRequests(t.Context(), &pb.ListMyRequestsRequest{}); err != nil {
		t.Fatal(err)
	}
	if res, err := admin.ListUsers(t.Context(), &pb.ListUsersRequest{}); err != nil || len(res.GetUsers()) != 0 {
		t.Fatalf("read created a user: %v, %v", res, err)
	}
	if _, err := admin.UpdateRequestDefaults(t.Context(), &pb.UpdateRequestDefaultsRequest{Defaults: &pb.RequestDefaults{AutoApprove: true}}); err != nil {
		t.Fatal(err)
	}
	defaults, err = admin.GetRequestDefaults(t.Context(), &pb.GetRequestDefaultsRequest{})
	if err != nil || !defaults.GetDefaults().GetAutoApprove() {
		t.Fatalf("updated defaults = %v, %v", defaults, err)
	}
	first := createForTest(t, carl, libraryMovieKind, 696506)
	if first.GetStatus() != approvedRequest {
		t.Fatalf("first request = %v", first)
	}
	adder.checkCall(t, 1, library.AddRequest{Kind: library.MediaMovie, TMDBID: 696506, RootFolderID: 1, QualityProfileID: 1, Seasons: []int{}})
	users, err := admin.ListUsers(t.Context(), &pb.ListUsersRequest{})
	if err != nil || len(users.GetUsers()) != 1 {
		t.Fatalf("users = %v, %v", users, err)
	}
	user := users.GetUsers()[0]
	if user.GetEmail() != "carl@example.com" || !user.GetAutoApprove() || user.GetRequestCount() != 1 || !user.GetCreatedAt().IsValid() {
		t.Fatalf("Carl = %v", user)
	}
	if _, err := admin.UpdateUser(t.Context(), &pb.UpdateUserRequest{Id: user.GetId()}); err != nil {
		t.Fatal(err)
	}
	second := createForTest(t, carl, libraryMovieKind, 693134)
	if second.GetStatus() != pendingRequest {
		t.Fatalf("second request = %v", second)
	}
	if _, err := admin.UpdateUser(t.Context(), &pb.UpdateUserRequest{Id: user.GetId(), AutoApprove: true}); err != nil {
		t.Fatal(err)
	}
	checkRequestState(t, admin, second.GetId(), pendingRequest, "carl@example.com", "")
	if adder.callCount() != 1 {
		t.Fatalf("updating user called Add %d times", adder.callCount())
	}
}

func TestApprovingCatalogSeasonSelectsItWithoutReplacingExistingSeasons(t *testing.T) {
	fixture := newRequestFixture(t, nil, nil, nil)
	fixture.placementDefaults()
	stored := fixture.catalogSeries(95396)
	fixture.sql(`INSERT INTO seasons VALUES ($1,1,true),($1,2,false)`, stored)
	fixture.sql(`INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview,aired_at)
		VALUES ($1,1,1,101,'Aired','',now()-interval '1 year'),($1,2,1,202,'Unaired','',NULL)`, stored)
	public, _ := fixture.clients(true, anaLogin)
	_, admin := fixture.clients(false, bobLogin)
	item := createForTest(t, public, requestSeries, 95396, 2)
	if item.GetStatus() != pendingRequest {
		t.Fatalf("public submission = %v", item)
	}
	if _, err := admin.ApproveRequest(t.Context(), &pb.ApproveRequestRequest{Id: item.GetId(), RootFolderId: 999, QualityProfileId: 999}); err != nil {
		t.Fatal(err)
	}
	title, err := public.GetTitle(t.Context(), &pb.GetTitleRequest{Kind: requestSeries, TmdbId: 95396})
	seasons := title.GetTitle().GetSeasons()
	if err != nil || len(seasons) != 2 || title.GetTitle().GetRequested() || !title.GetTitle().GetInLibrary() ||
		seasons[0].GetState() != pb.TitleSeasonState_TITLE_SEASON_STATE_SELECTED || seasons[0].GetAvailability() != pb.LibraryAvailability_LIBRARY_AVAILABILITY_MISSING ||
		seasons[1].GetState() != pb.TitleSeasonState_TITLE_SEASON_STATE_SELECTED || seasons[1].GetAvailability() != pb.LibraryAvailability_LIBRARY_AVAILABILITY_UPCOMING || seasons[1].GetNextAirDate() != "" {
		t.Fatalf("catalog seasons after approval = %v, %v", title, err)
	}
	item = checkRequestState(t, admin, item.GetId(), approvedRequest, anaLogin, bobLogin)
	if !item.GetInLibrary() || item.GetAvailability() != pb.LibraryAvailability_LIBRARY_AVAILABILITY_MISSING {
		t.Fatalf("approved item has no catalog state: %v", item)
	}
}

func TestPrivateCreateRequestUsesDefaultPlacementAndLoginIdentity(t *testing.T) {
	adder := new(requestAdder)
	fixture := newRequestFixture(t, nil, nil, adder)
	fixture.placementDefaults()
	const email = "a@b@example.com"
	for i, test := range []struct {
		login, requestedBy string
		tmdbID             int32
		kind               pb.LibraryMediaKind
		seasons            []int32
	}{
		{bobLogin, bobLogin, 696506, libraryMovieKind, nil},
		{email, "", 693134, libraryMovieKind, nil},
		{"x@host", "x@host", 100088, requestSeries, []int32{1}},
		{"Raw@GitHub", "Raw@GitHub", 100088, requestSeries, []int32{2}},
	} {
		t.Run(test.login, func(t *testing.T) {
			private, admin := fixture.clients(false, test.login)
			created := createForTest(t, private, test.kind, test.tmdbID, test.seasons...)
			if created.GetStatus() != approvedRequest {
				t.Fatalf("private submission = %v", created)
			}
			checkRequestState(t, admin, created.GetId(), approvedRequest, test.login, test.login)
			var requestedBy, accountEmail string
			if err := fixture.row(`SELECT COALESCE(r.requested_by, ''), COALESCE(u.email, '') FROM media_requests r
				LEFT JOIN users u ON u.id = r.user_id WHERE r.id=$1`, created.GetId()).Scan(&requestedBy, &accountEmail); err != nil ||
				requestedBy != test.requestedBy || (test.requestedBy == "" && accountEmail != email) || (test.requestedBy != "" && accountEmail != "") {
				t.Fatalf("stored requester login=%q account=%q, err=%v", requestedBy, accountEmail, err)
			}
			list, err := admin.ListUsers(t.Context(), &pb.ListUsersRequest{})
			wantCount := min(i, 1)
			if err != nil || len(list.GetUsers()) != wantCount ||
				(wantCount == 1 && (list.GetUsers()[0].GetEmail() != email || list.GetUsers()[0].GetRequestCount() != 1)) {
				t.Fatalf("requester accounts = %v, %v", list, err)
			}
			if i == 0 {
				adder.checkCall(t, 1, library.AddRequest{Kind: library.MediaMovie, TMDBID: 696506, RootFolderID: 1, QualityProfileID: 1, Seasons: []int{}})
			}
		})
	}
}

func TestApproveAndDeclineRequestHaveOneWinner(t *testing.T) {
	adder := new(requestAdder)
	fixture := newRequestFixture(t, nil, nil, adder)
	fixture.placementDefaults()
	public, _ := fixture.clients(true, anaLogin)
	_, admin := fixture.clients(false, bobLogin)
	pending := createForTest(t, public, libraryMovieKind, 696506)
	start := make(chan struct{})
	var approveErr, declineErr error
	var wg sync.WaitGroup
	wg.Go(func() {
		<-start
		_, approveErr = admin.ApproveRequest(t.Context(), &pb.ApproveRequestRequest{Id: pending.GetId()})
	})
	wg.Go(func() {
		<-start
		_, declineErr = admin.DeclineRequest(t.Context(), &pb.DeclineRequestRequest{Id: pending.GetId()})
	})
	close(start)
	wg.Wait()
	if (approveErr == nil) == (declineErr == nil) {
		t.Fatalf("expected exactly one decision: approve=%v, decline=%v", approveErr, declineErr)
	}
	if approveErr == nil {
		checkRequestCode(t, declineErr, connect.CodeFailedPrecondition)
		checkRequestState(t, admin, pending.GetId(), approvedRequest, anaLogin, bobLogin)
		adder.checkCall(t, 1, library.AddRequest{Kind: library.MediaMovie, TMDBID: 696506, RootFolderID: 1, QualityProfileID: 1, Seasons: []int{}})
	} else {
		checkRequestCode(t, approveErr, connect.CodeFailedPrecondition)
		checkRequestState(t, admin, pending.GetId(), declinedRequest, anaLogin, bobLogin)
		if count := adder.callCount(); count != 0 {
			t.Fatalf("decline won but Add was called %d times", count)
		}
	}
}
