package server_test

import (
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"connectrpc.com/connect"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/auth"
	armadarrv1 "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/server"
)

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	client := fstest.MapFS{
		"index.html":      {Data: []byte(`<div id="app"></div>`)},
		"assets/index.js": {Data: []byte(`console.log("client")`)},
		"assets/icon.svg": {Data: []byte(`<svg></svg>`)},
	}
	srv := httptest.NewServer(server.Private(client, auth.Dev(), builtinServices()))
	t.Cleanup(srv.Close)
	return srv
}

func builtinServices() []server.Service {
	return []server.Service{server.HealthService(), server.SessionService()}
}

func get(t *testing.T, srv *httptest.Server, path string) (status int, body string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+path, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(raw)
}

func TestServesClientPageAtRoot(t *testing.T) {
	srv := newServer(t)

	if _, body := get(t, srv, "/"); !strings.Contains(body, `<div id="app"></div>`) {
		t.Fatalf("GET / = %q, want the client page", body)
	}
}

func TestServesClientPageForClientRoutes(t *testing.T) {
	srv := newServer(t)

	for _, route := range []string{"/downloads", "/settings/indexers"} {
		if status, body := get(t, srv, route); status != http.StatusOK || !strings.Contains(body, `<div id="app"></div>`) {
			t.Errorf("GET %s = %d %q, want the client page", route, status, body)
		}
	}
}

func TestAnswersMissingClientFileWithNotFound(t *testing.T) {
	srv := newServer(t)

	if status, body := get(t, srv, "/assets/missing.js"); status != http.StatusNotFound {
		t.Fatalf("GET /assets/missing.js = %d %q, want 404", status, body)
	}
}

func TestDoesNotListClientDirectories(t *testing.T) {
	srv := newServer(t)

	if status, body := get(t, srv, "/assets/"); status != http.StatusNotFound {
		t.Fatalf("GET /assets/ = %d %q, want 404", status, body)
	}
}

func TestAnswersHealthCheckThroughContract(t *testing.T) {
	srv := newServer(t)
	client := armadarrv1connect.NewHealthServiceClient(srv.Client(), srv.URL+"/api")

	res, err := client.Check(t.Context(), connect.NewRequest(&armadarrv1.CheckRequest{}))
	if err != nil {
		t.Fatal(err)
	}

	if got := res.Msg.GetStatus(); got != armadarrv1.Status_STATUS_OK {
		t.Fatalf("status = %v, want STATUS_OK", got)
	}
}

func TestSurfacesMountSelectedServices(t *testing.T) {
	const (
		testPath     = "/armadarr.v1.TestService/"
		mismatchPath = "/armadarr.v1.PrivateService/"
	)
	privateRPC := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	services := append(builtinServices(),
		server.Service{Name: "armadarr.v1.TestService", Path: testPath, Handler: privateRPC},
		server.Service{Name: armadarrv1connect.HealthServiceName, Path: mismatchPath, Handler: privateRPC},
	)
	for _, tc := range []struct {
		name    string
		mount   func(client fs.FS, v auth.Verifier, services []server.Service) http.Handler
		surface armadarrv1.Surface
		status  int
	}{
		{"public", server.Public, armadarrv1.Surface_SURFACE_PUBLIC, http.StatusNotFound},
		{"private", server.Private, armadarrv1.Surface_SURFACE_PRIVATE, http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			verifier, login, token := auth.Dev(), "dev", ""
			if tc.surface == armadarrv1.Surface_SURFACE_PUBLIC {
				fixture, access := newAccess(t)
				verifier, login = access, "ana@example.com"
				token = accessToken(t, fixture.key, "current", "RS256", fixture.claims())
			}
			assertion := func(headers http.Header) {
				if token != "" {
					headers.Set("Cf-Access-Jwt-Assertion", token)
				}
			}
			handler := tc.mount(fstest.MapFS{}, verifier, services)
			for _, path := range []string{testPath, mismatchPath} {
				req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api"+path+"Read", http.NoBody)
				assertion(req.Header)
				recorder := httptest.NewRecorder()
				handler.ServeHTTP(recorder, req)
				if recorder.Code != tc.status {
					t.Errorf("GET %s status = %d, want %d", req.URL.Path, recorder.Code, tc.status)
				}
			}
			srv := httptest.NewServer(handler)
			t.Cleanup(srv.Close)
			base := srv.URL + "/api"
			health := armadarrv1connect.NewHealthServiceClient(srv.Client(), base)
			healthReq := connect.NewRequest(&armadarrv1.CheckRequest{})
			assertion(healthReq.Header())
			if res, err := health.Check(t.Context(), healthReq); err != nil || res.Msg.GetStatus() != armadarrv1.Status_STATUS_OK {
				t.Errorf("Check = %v, %v, want STATUS_OK", res, err)
			}
			session := armadarrv1connect.NewSessionServiceClient(srv.Client(), base)
			sessionReq := connect.NewRequest(&armadarrv1.GetSessionRequest{})
			assertion(sessionReq.Header())
			res, err := session.GetSession(t.Context(), sessionReq)
			if err != nil {
				t.Fatal(err)
			}
			if res.Msg.GetSurface() != tc.surface || res.Msg.GetLogin() != login {
				t.Errorf("GetSession = %v, want %s and %s", res.Msg, tc.surface, login)
			}
		})
	}
}

func TestSurfacesRejectCrossOriginPosts(t *testing.T) {
	for name, mount := range map[string]func(fs.FS, auth.Verifier, []server.Service) http.Handler{
		"public": server.Public, "private": server.Private,
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://armadarr.home/api"+armadarrv1connect.HealthServiceCheckProcedure, nil)
			req.Header.Set("Sec-Fetch-Site", "cross-site")
			res := httptest.NewRecorder()
			mount(fstest.MapFS{}, auth.Dev(), builtinServices()).ServeHTTP(res, req)
			if res.Code != http.StatusForbidden {
				t.Errorf("cross-origin POST status = %d, want 403", res.Code)
			}
		})
	}
}
