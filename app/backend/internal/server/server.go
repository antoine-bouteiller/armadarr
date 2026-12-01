// Package server composes the HTTP surface: the Connect API under /api and the client at /.
package server

import (
	"io/fs"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/auth"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

// Service is a Connect service offered for mounting.
type Service struct {
	Name    string // Fully qualified service name, not a request path.
	Path    string
	Handler http.Handler
}

var publicServices = []string{armadarrv1connect.HealthServiceName, armadarrv1connect.SessionServiceName}

// Public serves only the services explicitly made public, and the client.
func Public(client fs.FS, v auth.Verifier, services []Service) http.Handler {
	api := http.NewServeMux()
	for _, service := range services {
		// A public name must not authorize a different service's path.
		if slices.Contains(publicServices, service.Name) && service.Path == "/"+service.Name+"/" {
			api.Handle(service.Path, service.Handler)
		}
	}
	return auth.Require(auth.Public, v, surfaceHandler(client, api))
}

// Private serves every service, and the client.
func Private(client fs.FS, v auth.Verifier, services []Service) http.Handler {
	api := http.NewServeMux()
	for _, service := range services {
		api.Handle(service.Path, service.Handler)
	}
	return auth.Require(auth.Private, v, surfaceHandler(client, api))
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
