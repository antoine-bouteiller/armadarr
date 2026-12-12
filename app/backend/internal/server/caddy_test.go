package server_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/auth"
	armadarrv1 "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/server"
)

const adminHost = "armadarr.home"

func TestCaddyAdmitsOneTailscaleUserOnAdminHost(t *testing.T) {
	handler := server.Private(fstest.MapFS{}, auth.NewCaddy(adminHost), builtinServices(t))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = adminHost + ":443" // The Host Caddy passes, possibly with a port.
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	client := armadarrv1connect.NewSessionServiceClient(connect.NewClient(connecthttp.NewTransport(srv.Client(), srv.URL+"/api")))
	ctx, info := connect.NewClientContext(t.Context())
	info.RequestHeader().Set("Tailscale-User", " Ana@Example.com ") // No X-Forwarded-For: it is only for logs.
	res, err := client.GetSession(ctx, &armadarrv1.GetSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if res.GetSurface() != armadarrv1.Surface_SURFACE_PRIVATE || res.GetLogin() != "Ana@Example.com" {
		t.Fatalf("GetSession = %v, want private and the full login", res)
	}
}

func TestCaddyRefusesUnprovenIdentity(t *testing.T) {
	handler := server.Private(fstest.MapFS{}, auth.NewCaddy(adminHost), builtinServices(t))
	for _, tc := range []struct {
		name, host string
		users      []string
	}{
		{"missing", adminHost, nil},
		{"blank", adminHost, []string{"  "}},
		{"duplicate lines", adminHost, []string{"ana@example.com", "ana@example.com"}},
		{"combined values", adminHost, []string{"ana@example.com, eve@example.com"}},
		{"wrong host", "evil.example", []string{"ana@example.com"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+tc.host+"/api"+armadarrv1connect.SessionServiceGetSessionProcedure, http.NoBody)
			for _, user := range tc.users {
				req.Header.Add("Tailscale-User", user)
			}
			req.Header.Set("X-Forwarded-For", "100.64.0.2")
			requireUnauthorized(t, handler, req)
		})
	}
}
