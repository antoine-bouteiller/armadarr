package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/config"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

const memoryTitles = 2000

func memoryLibrary(t *testing.T) (root, tmdbURL string) {
	t.Helper()
	t.Setenv("ARMADARR_TEST_PROBE_LOG", "")
	useLibraryProbe(t)
	root = t.TempDir()
	for id := range memoryTitles {
		name := fmt.Sprintf("Movie %d (2012) {tmdb-%d}", id+1, id+1)
		folder := filepath.Join(root, name)
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		writeLibraryFixture(t, filepath.Join(folder, name+".mkv"))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"title":"Memory Movie","release_date":"2012-11-21","original_language":"en"}`)
	}))
	t.Cleanup(srv.Close)
	return root, srv.URL
}

func scanMemoryLibrary(t *testing.T, done <-chan error, client *connect.Client, db config.Postgres, root string) {
	t.Helper()
	tasks := armadarrv1connect.NewTaskServiceClient(client)
	settings := armadarrv1connect.NewLibrarySettingsServiceClient(client)
	previous := waitForLibraryTask(t, done, tasks, "library.scan", time.Time{})
	if _, err := settings.AddRootFolder(t.Context(), &pb.AddRootFolderRequest{Path: root, MediaKind: libraryMovieKind}); err != nil {
		t.Fatal(err)
	}
	waitForLibraryTask(t, done, tasks, "library.scan", previous)
	pool, err := database.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var files, snapshots int
	if err := pool.QueryRow(t.Context(), `SELECT count(*), count(media_info) FROM media_files`).Scan(&files, &snapshots); err != nil {
		t.Fatal(err)
	}
	if files != memoryTitles || snapshots != memoryTitles {
		t.Fatalf("scan recorded %d files and %d snapshots, want %d of each", files, snapshots, memoryTitles)
	}
}
