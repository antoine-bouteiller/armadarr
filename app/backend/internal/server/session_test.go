package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/auth"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/requests"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/users"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/server"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func TestSessionLocaleSharesTheRequesterAccount(t *testing.T) {
	ctx := t.Context()
	pool, err := database.Open(ctx, dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	requestDomain := requests.New(pool, nil, nil, nil, nil, nil, nil)
	if err := requestDomain.UpdateDefaults(ctx, requests.Defaults{AutoApprove: true}); err != nil {
		t.Fatal(err)
	}
	services := []server.Service{server.SessionService(users.New(pool), func(ctx context.Context) (bool, error) {
		defaults, err := requestDomain.Defaults(ctx)
		return defaults.AutoApprove, err
	})}
	client := func(handler http.Handler) armadarrv1connect.SessionServiceClient {
		srv := httptest.NewServer(handler)
		t.Cleanup(srv.Close)
		return armadarrv1connect.NewSessionServiceClient(connect.NewClient(connecthttp.NewTransport(srv.Client(), srv.URL+"/api")))
	}
	fixture, access := newAccess(t)
	public := client(server.Public(fstest.MapFS{}, access, services))
	publicCtx, publicInfo := connect.NewClientContext(ctx)
	publicInfo.RequestHeader().Set("Cf-Access-Jwt-Assertion", accessToken(t, fixture.key, "current", "RS256", fixture.claims()))
	privateHandler := server.Private(fstest.MapFS{}, auth.NewCaddy(adminHost), services)
	private := client(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = adminHost
		privateHandler.ServeHTTP(w, r)
	}))
	privateCtx := func(login string) context.Context {
		ctx, info := connect.NewClientContext(ctx)
		info.RequestHeader().Set("Tailscale-User", login)
		return ctx
	}
	get := func(ctx context.Context, client armadarrv1connect.SessionServiceClient, locale string, editable bool) {
		t.Helper()
		res, err := client.GetSession(ctx, &pb.GetSessionRequest{})
		if err != nil || res.GetLocale() != locale || res.GetLocaleEditable() != editable {
			t.Fatalf("GetSession = %v, %v; want locale %q (editable: %t)", res, err, locale, editable)
		}
	}
	update := func(ctx context.Context, client armadarrv1connect.SessionServiceClient, locale string) error {
		_, err := client.UpdateLocale(ctx, &pb.UpdateLocaleRequest{Locale: locale})
		return err
	}
	checkError := func(err error, code connect.Code, reason string) {
		t.Helper()
		if connect.CodeOf(err) != code || rpcerror.Detail(err).GetReason() != reason {
			t.Fatalf("UpdateLocale = %v (detail %v), want %v with %q", err, rpcerror.Detail(err), code, reason)
		}
	}

	ana := privateCtx("Ana@Example.com")
	admin := privateCtx("admin@github")
	get(publicCtx, public, "", true)
	get(ana, private, "", true)
	get(admin, private, "", false)
	checkError(update(admin, private, "fr"), connect.CodeFailedPrecondition, "locale_not_stored")
	checkError(update(publicCtx, public, "fr-CA"), connect.CodeInvalidArgument, "unsupported_locale")
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("after reads and rejected updates found %d users, %v", count, err)
	}

	if err := update(publicCtx, public, "en"); err != nil {
		t.Fatal(err)
	}
	var email, username, locale string
	var autoApprove bool
	if err := pool.QueryRow(ctx, `SELECT email, username, locale, auto_approve FROM users`).Scan(&email, &username, &locale, &autoApprove); err != nil {
		t.Fatal(err)
	}
	if email != "ana@example.com" || username != email || locale != "en" || !autoApprove {
		t.Fatalf("created user = %q, %q, %q, %t", email, username, locale, autoApprove)
	}
	get(publicCtx, public, "en", true)
	get(ana, private, "en", true)
	if err := update(ana, private, "fr"); err != nil {
		t.Fatal(err)
	}
	get(publicCtx, public, "fr", true)

	if err := requestDomain.UpdateDefaults(ctx, requests.Defaults{}); err != nil {
		t.Fatal(err)
	}
	if err := update(publicCtx, public, ""); err != nil {
		t.Fatal(err)
	}
	get(publicCtx, public, "", true)
	get(ana, private, "", true)
	var automatic bool
	if err := pool.QueryRow(ctx, `SELECT locale IS NULL, auto_approve FROM users WHERE email = $1`, email).Scan(&automatic, &autoApprove); err != nil || !automatic || !autoApprove {
		t.Fatalf("cleared locale: automatic = %t, auto_approve = %t, %v", automatic, autoApprove, err)
	}

	pool.Close()
	res, err := public.GetSession(publicCtx, &pb.GetSessionRequest{})
	if err != nil || res.GetSurface() != pb.Surface_SURFACE_PUBLIC || res.GetLogin() != email || res.GetLocale() != "" || !res.GetLocaleEditable() {
		t.Fatalf("GetSession with a failed locale lookup = %v, %v; want the verified session with browser locale", res, err)
	}
}
