// Package server composes the HTTP surface: the Connect API under /api and the client at /.
package server

import (
	"io/fs"
	"net/http"
	"path"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/auth"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

// Service registers a Connect service's handlers.
type Service func(*connect.Server)

var publicServices = []string{armadarrv1connect.HealthServiceName, armadarrv1connect.SessionServiceName, armadarrv1connect.RequestServiceName}

// Public serves only the services explicitly made public, and the client.
func Public(client fs.FS, v auth.Verifier, services []Service) http.Handler {
	api := http.NewServeMux()
	connecthttp.Mount(publicMux{api}, rpcServer(services))
	return auth.Require(auth.Public, v, surfaceHandler(client, api))
}

// publicMux drops every route outside publicServices, whichever service registered it.
type publicMux struct{ *http.ServeMux }

func (m publicMux) Handle(pattern string, handler http.Handler) {
	if slices.ContainsFunc(publicServices, func(name string) bool { return strings.HasPrefix(pattern, "/"+name+"/") }) {
		m.ServeMux.Handle(pattern, handler)
	}
}

// Private serves every service, and the client.
func Private(client fs.FS, v auth.Verifier, services []Service) http.Handler {
	api := http.NewServeMux()
	connecthttp.Mount(api, rpcServer(services), connecthttp.WithConditionalOptions(privateOptions))
	return auth.Require(auth.Private, v, surfaceHandler(client, api))
}

func privateOptions(spec connect.Spec) []connecthttp.Option {
	if spec.Procedure == armadarrv1connect.DownloadQueueServiceAddDownloadProcedure {
		// Connect JSON encodes the 8 MiB torrent file as base64.
		return []connecthttp.Option{connecthttp.WithReadMaxBytes(12 << 20)}
	}
	return nil
}

func rpcServer(services []Service) *connect.Server {
	server := connect.NewServer()
	for _, register := range services {
		register(server)
	}
	return server
}

func surfaceHandler(client fs.FS, api http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/", http.StripPrefix("/api", api))
	mux.Handle("/", clientHandler(client))
	return http.NewCrossOriginProtection().Handler(mux)
}

// clientHandler serves the client's files, and index.html for client routes: paths without an
// extension that name no file. It never lists a directory, which http.FileServerFS would do for one
// without an index.html, and it answers 404 for a missing file so a stale asset does not get HTML.
func clientHandler(client fs.FS) http.Handler {
	files := http.FileServerFS(client)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		info, err := fs.Stat(client, name)
		switch {
		case name == "" || (err != nil && path.Ext(name) == ""):
			http.ServeFileFS(w, r, client, "index.html")
		case err != nil || info.IsDir():
			http.NotFound(w, r)
		default:
			files.ServeHTTP(w, r)
		}
	})
}
