// Package server composes the HTTP surface: the Connect API under /api and the client at /.
package server

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

// Handler serves the Connect API under /api and the client everywhere else.
func Handler(client fs.FS) http.Handler {
	api := http.NewServeMux()
	api.Handle(armadarrv1connect.NewHealthServiceHandler(healthServer{}))

	mux := http.NewServeMux()
	mux.Handle("/api/", http.StripPrefix("/api", api))
	mux.Handle("/", clientHandler(client))
	return mux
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
