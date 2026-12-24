package server_test

import (
	"context"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/auth"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/system"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/users"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	armadarrv1 "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/server"
	systemservice "github.com/antoine-bouteiller/armadarr/app/backend/internal/services/system"
)

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	client := fstest.MapFS{
		"index.html":      {Data: []byte(`<div id="app"></div>`)},
		"assets/index.js": {Data: []byte(`console.log("client")`)},
		"assets/icon.svg": {Data: []byte(`<svg></svg>`)},
	}
	srv := httptest.NewServer(server.Private(client, auth.Dev(), builtinServices(t)))
	t.Cleanup(srv.Close)
	return srv
}

func builtinServices(t *testing.T) []server.Service {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return []server.Service{server.HealthService(), server.SessionService(users.New(pool), func(context.Context) (bool, error) { return false, nil })}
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
	client := armadarrv1connect.NewHealthServiceClient(connect.NewClient(connecthttp.NewTransport(srv.Client(), srv.URL+"/api")))

	res, err := client.Check(t.Context(), &armadarrv1.CheckRequest{})
	if err != nil {
		t.Fatal(err)
	}

	if got := res.GetStatus(); got != armadarrv1.Status_STATUS_OK {
		t.Fatalf("status = %v, want STATUS_OK", got)
	}
}

func TestSurfacesMountSelectedServices(t *testing.T) {
	// The second shares a public service's name as a prefix.
	procedures := []string{
		"/armadarr.v1.TestService/Read",
		"/" + armadarrv1connect.HealthServiceName + "Admin/Read",
		armadarrv1connect.DownloadClientServiceListClientsProcedure,
		armadarrv1connect.DownloadQueueServiceDeleteDownloadsProcedure,
		armadarrv1connect.DownloadActivityServiceResolveRemovalProcedure,
		armadarrv1connect.GrabbingServiceGrabProcedure,
		armadarrv1connect.ProfileServiceListQualityProfilesProcedure,
		armadarrv1connect.ProfileSyncServiceUpdateSyncSettingsProcedure,
		armadarrv1connect.LibraryServiceGetMovieProcedure,
		armadarrv1connect.LibrarySettingsServiceListRootFoldersProcedure,
		armadarrv1connect.SubtitlesServiceListMissingSubtitlesProcedure,
		armadarrv1connect.SubtitlesServiceSearchSubtitlesProcedure,
		armadarrv1connect.SubtitlesServiceCheckSubtitleProcedure,
		armadarrv1connect.SubtitlesServiceReviewSubtitleProcedure,
		armadarrv1connect.SubtitlesServiceDeleteSubtitleProcedure,
		armadarrv1connect.SubtitleProvidersServiceListSubtitleProvidersProcedure,
		armadarrv1connect.SubtitleProvidersServiceTestSubtitleProviderProcedure,
		armadarrv1connect.SubtitleTranslationServiceListTranslationProvidersProcedure,
		armadarrv1connect.SubtitleTranslationServiceUpdateTranslationProviderProcedure,
	}
	watchSystem := systemservice.New(system.New("", nil))
	services := append(builtinServices(t), watchSystem.Register, func(s *connect.Server) {
		for _, procedure := range procedures {
			s.Register(connect.Method{
				Spec: connect.Spec{Procedure: procedure},
				Handler: func(_ context.Context, _ connect.Spec, stream connect.ServerStream) error {
					if err := stream.Receive(&armadarrv1.CheckRequest{}); err != nil {
						return err
					}
					return stream.Send(&armadarrv1.CheckResponse{})
				},
			})
		}
	})
	for _, tc := range []struct {
		name    string
		mount   func(client fs.FS, v auth.Verifier, services []server.Service) http.Handler
		surface armadarrv1.Surface
		status  int
	}{
		{"public", server.Public, armadarrv1.Surface_SURFACE_PUBLIC, http.StatusNotFound},
		{"private", server.Private, armadarrv1.Surface_SURFACE_PRIVATE, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			verifier, login, token := auth.Dev(), "dev", ""
			if tc.surface == armadarrv1.Surface_SURFACE_PUBLIC {
				fixture, access := newAccess(t)
				verifier, login = access, "ana@example.com"
				token = accessToken(t, fixture.key, "current", "RS256", fixture.claims())
			}
			assertion := func(set func(key, value string)) {
				if token != "" {
					set("Cf-Access-Jwt-Assertion", token)
				}
			}
			handler := tc.mount(fstest.MapFS{}, verifier, services)
			for _, procedure := range procedures {
				req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api"+procedure, strings.NewReader("{}"))
				req.Header.Set("Content-Type", "application/json")
				assertion(req.Header.Set)
				recorder := httptest.NewRecorder()
				handler.ServeHTTP(recorder, req)
				if recorder.Code != tc.status {
					t.Errorf("POST %s status = %d, want %d", req.URL.Path, recorder.Code, tc.status)
				}
			}
			srv := httptest.NewServer(handler)
			t.Cleanup(srv.Close)
			base := srv.URL + "/api"
			client := connect.NewClient(connecthttp.NewTransport(srv.Client(), base))
			health := armadarrv1connect.NewHealthServiceClient(client)
			healthCtx, healthInfo := connect.NewClientContext(t.Context())
			assertion(healthInfo.RequestHeader().Set)
			if res, err := health.Check(healthCtx, &armadarrv1.CheckRequest{}); err != nil || res.GetStatus() != armadarrv1.Status_STATUS_OK {
				t.Errorf("Check = %v, %v, want STATUS_OK", res, err)
			}
			session := armadarrv1connect.NewSessionServiceClient(client)
			sessionCtx, sessionInfo := connect.NewClientContext(t.Context())
			assertion(sessionInfo.RequestHeader().Set)
			res, err := session.GetSession(sessionCtx, &armadarrv1.GetSessionRequest{})
			if err != nil {
				t.Fatal(err)
			}
			if res.GetSurface() != tc.surface || res.GetLogin() != login {
				t.Errorf("GetSession = %v, want %s and %s", res, tc.surface, login)
			}

			watchCtx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			watchCtx, watchInfo := connect.NewClientContext(watchCtx)
			assertion(watchInfo.RequestHeader().Set)
			statusClient := armadarrv1connect.NewSystemServiceClient(client)
			stream, err := statusClient.WatchSystemStatus(watchCtx, &armadarrv1.WatchSystemStatusRequest{})
			var status *armadarrv1.WatchSystemStatusResponse
			if err == nil {
				defer stream.Close()
				status, err = stream.Receive()
			}
			if tc.surface == armadarrv1.Surface_SURFACE_PUBLIC {
				if err == nil || connect.CodeOf(err) != connect.CodeUnimplemented {
					t.Errorf("public WatchSystemStatus = %v, %v; want unimplemented", status, err)
				}
			} else if err != nil || status.GetStatus() == nil {
				t.Errorf("private WatchSystemStatus = %v, %v; want a status", status, err)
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
			mount(fstest.MapFS{}, auth.Dev(), builtinServices(t)).ServeHTTP(res, req)
			if res.Code != http.StatusForbidden {
				t.Errorf("cross-origin POST status = %d, want 403", res.Code)
			}
		})
	}
}
