package indexers_test

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"testing/fstest"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/auth"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/config"
	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/server"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/indexers"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func TestListIndexersIsPrivateAndIncludesDisabledBuiltins(t *testing.T) {
	t.Parallel()
	service := newIndexerService(t, dbtest.New(t), http.DefaultClient)
	public := indexerClient(t, server.Public(fstest.MapFS{}, auth.Dev(), []server.Service{service.Register}))
	_, err := public.ListIndexers(t.Context(), &pb.ListIndexersRequest{})
	requireCode(t, err, connect.CodeUnimplemented)

	private := privateIndexerClient(t, service)
	res, err := private.ListIndexers(t.Context(), &pb.ListIndexersRequest{})
	requireSuccess(t, err)
	var names []string
	for _, row := range res.GetIndexers() {
		if row.GetEnabled() || row.GetId() <= 0 || row.GetKind() == pb.IndexerKind_INDEXER_KIND_UNSPECIFIED {
			t.Fatalf("unexpected initial indexer: %v", row)
		}
		names = append(names, row.GetName())
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"EZTV", "Knaben", "LimeTorrents", "Nyaa.si", "YggReborn"}) {
		t.Fatalf("initial indexers: %v", names)
	}
}

func newIndexerService(t *testing.T, db config.Postgres, client *http.Client, drivers ...core.Driver) *indexers.Service {
	t.Helper()
	pool, err := database.Open(t.Context(), db)
	requireSuccess(t, err)
	t.Cleanup(pool.Close)
	cipher, err := secrets.New(make([]byte, 32))
	requireSuccess(t, err)
	store := core.NewStore(pool, cipher)
	issues := tasks.NewStore(pool)
	clients := core.Clients{Direct: client, Solving: client}
	x := core.New(store, drivers, clients, issues.Reporter("indexers.calls"), tasks.NewManager(issues))
	return indexers.New(x, store, clients)
}

func privateIndexerClient(t *testing.T, service *indexers.Service) armadarrv1connect.IndexerServiceClient {
	t.Helper()
	return indexerClient(t, server.Private(fstest.MapFS{}, auth.Dev(), []server.Service{service.Register}))
}

func indexerClient(t *testing.T, handler http.Handler) armadarrv1connect.IndexerServiceClient {
	t.Helper()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	return armadarrv1connect.NewIndexerServiceClient(connect.NewClient(connecthttp.NewTransport(httpServer.Client(), httpServer.URL+"/api")))
}

func requireSuccess(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func requireCode(t *testing.T, err error, want connect.Code) {
	t.Helper()
	if got := connect.CodeOf(err); got != want {
		t.Fatalf("RPC error = %v, want %s", err, want)
	}
}
