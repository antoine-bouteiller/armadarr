package plex_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/protobuf/proto"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/auth"
	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/plex"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	plexapi "github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/plex"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/server"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/plex"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

type plexDB struct {
	exec func(context.Context, string) error
	scan func(context.Context, string, ...any) error
}

func newPlexService(t *testing.T, upstreamURL string, httpClient *http.Client) (*plex.Service, plexDB, *secrets.Cipher) {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cipher, err := secrets.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	account := plexapi.New(upstreamURL, httpClient)
	db := plexDB{
		exec: func(ctx context.Context, query string) error {
			_, err := pool.Exec(ctx, query)
			return err
		},
		scan: func(ctx context.Context, query string, dest ...any) error {
			return pool.QueryRow(ctx, query).Scan(dest...)
		},
	}
	return plex.New(core.New(pool, cipher, account, httpClient)), db, cipher
}

func servePlex(t *testing.T, service *plex.Service) armadarrv1connect.PlexServiceClient {
	t.Helper()
	srv := httptest.NewServer(server.Private(fstest.MapFS{}, auth.Dev(), []server.Service{service.Register}))
	t.Cleanup(srv.Close)
	client := connect.NewClient(connecthttp.NewTransport(srv.Client(), srv.URL+"/api"))
	return armadarrv1connect.NewPlexServiceClient(client)
}

func TestPlexSettingsArePrivate(t *testing.T) {
	service, _, _ := newPlexService(t, "", nil)
	private := servePlex(t, service)
	res, err := private.GetPlex(t.Context(), &pb.GetPlexRequest{})
	if err != nil || !proto.Equal(res.GetLink(), &pb.PlexLink{}) {
		t.Fatalf("private GetPlex = %v, %v; want empty link", res, err)
	}

	public := server.Public(fstest.MapFS{}, auth.Dev(), []server.Service{service.Register})
	for _, procedure := range []string{
		armadarrv1connect.PlexServiceGetPlexProcedure,
		armadarrv1connect.PlexServiceStartPlexLinkProcedure,
		armadarrv1connect.PlexServiceCheckPlexLinkProcedure,
		armadarrv1connect.PlexServiceListPlexTargetsProcedure,
		armadarrv1connect.PlexServiceSelectPlexTargetProcedure,
		armadarrv1connect.PlexServiceUnlinkPlexProcedure,
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api"+procedure, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		public.ServeHTTP(res, req)
		if res.Code != http.StatusNotFound {
			t.Errorf("public %s = HTTP %d; want 404", procedure, res.Code)
		}
	}
}
