package indexers_test

import (
	"cmp"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/auth"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/server"
)

func TestCreateTorznabIndexerReportsTakenName(t *testing.T) {
	t.Parallel()
	api := privateIndexerClient(t, newIndexerService(t, dbtest.New(t), http.DefaultClient))
	_, err := api.CreateTorznabIndexer(t.Context(), &pb.CreateTorznabIndexerRequest{
		Name: "Knaben", Settings: &pb.TorznabSettings{Url: "https://feed.example/api"},
	})
	requireCode(t, err, connect.CodeAlreadyExists)
	detail := rpcerror.Detail(err)
	if detail.GetReason() != "indexer_name_taken" || detail.GetParams()["name"] != "Knaben" {
		t.Fatalf("detail = %v, want indexer_name_taken with name Knaben", detail)
	}
}

func TestTorznabIndexerLifecycleDoesNotChangeOtherIndexers(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := dbtest.New(t)
	api := privateIndexerClient(t, newIndexerService(t, db, http.DefaultClient))
	before, err := api.ListIndexers(ctx, &pb.ListIndexersRequest{})
	requireSuccess(t, err)
	const key = "feed-api-key"
	first, err := api.CreateTorznabIndexer(ctx, &pb.CreateTorznabIndexerRequest{
		Name: "Feed A", Settings: &pb.TorznabSettings{Url: "https://first.example/api"}, ApiKey: new(key),
	})
	requireSuccess(t, err)
	second, err := api.CreateTorznabIndexer(ctx, &pb.CreateTorznabIndexerRequest{
		Name: "Feed B", Settings: &pb.TorznabSettings{Url: "https://second.example/api"}, LastResort: new(true),
	})
	requireSuccess(t, err)
	_, err = api.UpdateIndexer(ctx, &pb.UpdateIndexerRequest{Id: second.GetIndexer().GetId(), Name: new("Feed A")})
	requireCode(t, err, connect.CodeAlreadyExists)
	firstRow, secondRow := first.GetIndexer(), second.GetIndexer()
	if firstRow.GetId() == secondRow.GetId() || firstRow.GetEnabled() || secondRow.GetEnabled() ||
		!firstRow.GetHasApiKey() || !firstRow.GetRss() || secondRow.GetHasApiKey() || secondRow.GetRss() || !secondRow.GetLastResort() {
		t.Fatalf("unexpected initial Torznab rows: %v and %v", firstRow, secondRow)
	}
	requireWireHides(t, first, key)
	listed := findIndexer(t, api, "Feed A")
	if !proto.Equal(firstRow, listed) || !proto.Equal(secondRow, findIndexer(t, api, "Feed B")) {
		t.Fatal("created indexers do not appear in the list as saved")
	}
	requireWireHides(t, listed, key)

	edited, err := api.UpdateIndexer(ctx, &pb.UpdateIndexerRequest{
		Id: firstRow.GetId(), Name: new("Renamed"), Enabled: new(true),
		CredentialChange: &pb.UpdateIndexerRequest_ClearApiKey{ClearApiKey: &emptypb.Empty{}},
	})
	requireSuccess(t, err)
	if row := edited.GetIndexer(); row.GetId() != firstRow.GetId() || row.GetName() != "Renamed" || !row.GetEnabled() || row.GetHasApiKey() {
		t.Fatalf("rename, explicit enable, and API key clear did not preserve identity: %v", row)
	}

	pool, err := database.Open(ctx, db)
	requireSuccess(t, err)
	defer pool.Close()
	_, err = pool.Exec(ctx, `INSERT INTO indexer_calls (indexer_id, occurred_at, kind, query, elapsed_ms) VALUES ($1, now(), 'test', '', 10)`, firstRow.GetId())
	requireSuccess(t, err)
	_, err = api.DeleteTorznabIndexer(ctx, &pb.DeleteTorznabIndexerRequest{Id: firstRow.GetId()})
	requireSuccess(t, err)
	_, err = api.DeleteTorznabIndexer(ctx, &pb.DeleteTorznabIndexerRequest{Id: firstRow.GetId()})
	requireCode(t, err, connect.CodeNotFound)
	_, err = api.DeleteTorznabIndexer(ctx, &pb.DeleteTorznabIndexerRequest{Id: before.GetIndexers()[0].GetId()})
	requireCode(t, err, connect.CodeFailedPrecondition)

	remaining, err := api.ListIndexers(ctx, &pb.ListIndexersRequest{})
	requireSuccess(t, err)
	want := append(slices.Clone(before.GetIndexers()), secondRow)
	got := remaining.GetIndexers()
	slices.SortFunc(want, compareIndexerID)
	slices.SortFunc(got, compareIndexerID)
	if !slices.EqualFunc(got, want, equalIndexers) {
		t.Fatalf("remaining indexers = %v, want %v", got, want)
	}
	var count int
	requireSuccess(t, pool.QueryRow(ctx, `SELECT count(*) FROM indexer_calls WHERE indexer_id = $1`, firstRow.GetId()).Scan(&count))
	if count != 0 {
		t.Fatalf("removed indexer still has %d call records", count)
	}
}

func compareIndexerID(a, b *pb.Indexer) int { return cmp.Compare(a.GetId(), b.GetId()) }
func equalIndexers(a, b *pb.Indexer) bool   { return proto.Equal(a, b) }

func TestTorznabCategoriesUsesDraftOrMatchingSavedKeyWithoutMutatingFeed(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	const savedKey, draftKey = "saved-feed-key", "draft-feed-key"
	var requests atomic.Int32
	var reply atomic.Int32
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		key := savedKey
		switch r.URL.Path {
		case "/draft":
			key = draftKey
		case "/open":
			key = ""
		}
		if r.URL.Query().Get("t") != "caps" || r.URL.Query().Get("apikey") != key || r.URL.Query().Get("cat") != "" {
			t.Error("Torznab categories requested with the wrong operation, credential or filter")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch reply.Load() {
		case 1:
			_, _ = io.WriteString(w, "<malformed "+r.URL.String()) //nolint:gosec // exercise a site echoing private request data
			return
		case 2:
			_, _ = io.WriteString(w, `<caps><categories><category id="2000" name="`+key+`"/></categories></caps>`)
			return
		}
		_, _ = io.WriteString(w, `<caps><categories>
			<category id="2000" name="Movies"><subcat id="2040" name="HD"/></category>
			<category id="5000" name="TV"/>
		</categories></caps>`)
	}))
	defer feed.Close()

	db := dbtest.New(t)
	service := newIndexerService(t, db, feed.Client())
	private := server.Private(fstest.MapFS{}, auth.Dev(), []server.Service{service.Register})
	api := indexerClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, armadarrv1connect.IndexerServiceGetTorznabCategoriesProcedure) && (r.Method != http.MethodPost || r.URL.RawQuery != "") {
			t.Error("credentials in a category request must be sent in a POST body, not the HTTP request URL")
		}
		private.ServeHTTP(w, r)
	}))
	draftURL := feed.URL + "/draft"
	draft, err := api.GetTorznabCategories(ctx, &pb.GetTorznabCategoriesRequest{
		Url:        draftURL,
		Credential: &pb.GetTorznabCategoriesRequest_ApiKey{ApiKey: draftKey},
	})
	requireSuccess(t, err)
	requireWireHides(t, draft, draftKey, draftURL)
	movies := draft.GetMovies()
	if len(movies) != 2 || movies[1].GetId() != 2040 || !strings.Contains(movies[1].GetLabel(), "Movies") ||
		!strings.Contains(movies[1].GetLabel(), "HD") || len(draft.GetSeries()) != 1 || draft.GetSeries()[0].GetLabel() != "TV" {
		t.Fatalf("categories = %v, want named Movies, Movies HD and TV categories", draft)
	}

	savedURL := feed.URL + "/saved"
	created, err := api.CreateTorznabIndexer(ctx, &pb.CreateTorznabIndexerRequest{
		Name:     "Named feed",
		Settings: &pb.TorznabSettings{Url: savedURL}, ApiKey: new(savedKey),
	})
	requireSuccess(t, err)
	id := created.GetIndexer().GetId()
	open, err := api.GetTorznabCategories(ctx, &pb.GetTorznabCategoriesRequest{Url: feed.URL + "/open"})
	requireSuccess(t, err)
	if !proto.Equal(draft, open) {
		t.Fatal("public feed did not return the same advertised categories without credentials")
	}

	usingSavedKey := &pb.GetTorznabCategoriesRequest_SavedIndexerId{SavedIndexerId: id}
	beforeReject := requests.Load()
	_, err = api.GetTorznabCategories(ctx, &pb.GetTorznabCategoriesRequest{Url: draftURL, Credential: usingSavedKey})
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = api.GetTorznabCategories(ctx, &pb.GetTorznabCategoriesRequest{Url: draftURL + "?apikey=" + draftKey})
	requireCode(t, err, connect.CodeInvalidArgument)
	if requests.Load() != beforeReject {
		t.Fatal("mismatched saved URL or URL with an embedded key reached an upstream server")
	}
	res, err := api.GetTorznabCategories(ctx, &pb.GetTorznabCategoriesRequest{Url: savedURL, Credential: usingSavedKey})
	requireSuccess(t, err)
	if !proto.Equal(draft, res) {
		t.Fatalf("lookups with draft and saved credentials yielded different categories: %v and %v", draft, res)
	}

	_, err = api.UpdateIndexer(ctx, &pb.UpdateIndexerRequest{Id: id, Settings: &pb.IndexerSettings{
		Kind: &pb.IndexerSettings_Torznab{Torznab: &pb.TorznabSettings{Url: savedURL, MovieCategories: []int32{movies[1].GetId()}}},
	}})
	requireSuccess(t, err)
	for _, mode := range []int32{1, 2} {
		reply.Store(mode)
		_, err = api.GetTorznabCategories(ctx, &pb.GetTorznabCategoriesRequest{Url: savedURL, Credential: usingSavedKey})
		requireCode(t, err, connect.CodeUnavailable)
		for _, forbidden := range []string{savedURL, savedKey, "malformed"} {
			if strings.Contains(err.Error(), forbidden) {
				t.Fatal("lookup error exposes an upstream URL, API key or parse details")
			}
		}
	}
	row := findIndexer(t, api, "Named feed")
	if !row.GetHasApiKey() || !slices.Equal(row.GetSettings().GetTorznab().GetMovieCategories(), []int32{2040}) {
		t.Fatal("lookup failure changed saved credentials or category selection")
	}
	pool, err := database.Open(ctx, db)
	requireSuccess(t, err)
	defer pool.Close()
	var count int
	requireSuccess(t, pool.QueryRow(ctx, `SELECT count(*) FROM indexer_calls`).Scan(&count))
	if count != 0 {
		t.Fatalf("category lookups were recorded as %d calls", count)
	}
}
