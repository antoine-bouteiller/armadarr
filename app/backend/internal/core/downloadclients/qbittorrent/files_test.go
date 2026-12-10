package qbittorrent

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
)

func filesSession(t *testing.T, state string) downloadclients.Session {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/torrents/info":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]string{{"hash": r.URL.Query().Get("hashes"), "state": state, "save_path": "/srv/downloads/tv"}})
		case "/api/v2/torrents/files":
			_, _ = w.Write([]byte(`[{"name":"Show.S01/E01.mkv","size":100,"priority":1,"progress":1},{"name":"Show.S01/E02.mkv","size":200,"priority":0,"progress":0.5}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	session, err := (Driver{}).Open(fmt.Appendf(nil, `{"url":%q}`, srv.URL), nil)
	if err != nil {
		t.Fatal(err)
	}

	return session
}

func TestFilesReturnsTheManifestOfACompletedTorrent(t *testing.T) {
	// Every state the driver maps to Completed, including the ones before and after qBittorrent 5.0.
	for _, state := range []string{"uploading", "forcedUP", "stalledUP", "queuedUP", "pausedUP", "stoppedUP"} {
		t.Run(state, func(t *testing.T) {
			got, err := filesSession(t, state).Files(t.Context(), strings.Repeat("a", 40))
			if err != nil {
				t.Fatal(err)
			}

			want := downloadclients.Manifest{SavePath: "/srv/downloads/tv", Files: []downloadclients.ManifestFile{
				{Name: "Show.S01/E01.mkv", Size: 100, Priority: 1, Progress: 1},
				{Name: "Show.S01/E02.mkv", Size: 200, Priority: 0, Progress: 0.5},
			}}
			if got.SavePath != want.SavePath || !slices.Equal(got.Files, want.Files) {
				t.Fatalf("Files = %+v, want %+v", got, want)
			}
		})
	}
}

func TestFilesFailsWhileTheTorrentIsNotCompleted(t *testing.T) {
	for _, state := range []string{"moving", "downloading", "stalledDL", "checkingUP", "error", "someFutureState"} {
		t.Run(state, func(t *testing.T) {
			_, err := filesSession(t, state).Files(t.Context(), strings.Repeat("a", 40))

			var failure *downloadclients.Error
			if !errors.As(err, &failure) || failure.Reason != downloadclients.InvalidResponse {
				t.Fatalf("Files = %v, want an InvalidResponse failure", err)
			}
		})
	}
}
