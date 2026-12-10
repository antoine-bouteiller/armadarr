package qbittorrent_test

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/qbittorrent"
)

const (
	torrentInfo  = "/api/v2/torrents/info"
	torrentFiles = "/api/v2/torrents/files"
)

func completed(state string) bool { return state == "uploading" }

// filesStub answers each info read with the next entry of infos, then the same file list.
func filesStub(t *testing.T, infos [][]map[string]any, files any) (*qbittorrent.Client, *recorder) {
	t.Helper()

	var reads atomic.Int32

	mux := http.NewServeMux()
	mux.HandleFunc(torrentInfo, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, infos[min(int(reads.Add(1))-1, len(infos)-1)])
	})
	mux.HandleFunc(torrentFiles, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, files) })
	srv, rec := newStub(t, mux)

	return newClient(t, srv.URL, "", ""), rec
}

func info(state, savePath string) []map[string]any { return infoOf(hashA, state, savePath) }

func infoOf(hash, state, savePath string) []map[string]any {
	return []map[string]any{{"hash": hash, "state": state, "save_path": savePath}}
}

func TestFilesReadsInfoThenFilesThenInfoAgain(t *testing.T) {
	t.Parallel()

	listing := []map[string]any{
		{"name": "Show.S01/Show.S01E02.mkv", "size": 104857600, "priority": 1, "progress": 1},
		{"name": "Show.S01/Show.S01E03.mkv", "size": 7, "priority": 0, "progress": 0.5},
	}
	c, rec := filesStub(t, [][]map[string]any{info("uploading", "/srv/downloads/tv")}, listing)

	got, err := c.Files(t.Context(), hashA, completed)
	if err != nil {
		t.Fatalf("Files: %v", err)
	}

	want := qbittorrent.TorrentFiles{SavePath: "/srv/downloads/tv", Files: []qbittorrent.TorrentFile{
		{Name: "Show.S01/Show.S01E02.mkv", Size: 104857600, Priority: 1, Progress: 1},
		{Name: "Show.S01/Show.S01E03.mkv", Size: 7, Priority: 0, Progress: 0.5},
	}}
	if got.SavePath != want.SavePath || !slices.Equal(got.Files, want.Files) {
		t.Fatalf("Files = %+v, want %+v", got, want)
	}

	if summary := rec.summary(); !slices.Equal(summary, []string{"GET " + torrentInfo, "GET " + torrentFiles, "GET " + torrentInfo}) {
		t.Fatalf("requests = %v, want info, files, info", summary)
	}

	if q := rec.last(torrentInfo).Query.Get("hashes"); q != hashA {
		t.Fatalf("info hashes = %q, want %q", q, hashA)
	}

	if q := rec.last(torrentFiles).Query.Get("hash"); q != hashA {
		t.Fatalf("files hash = %q, want %q", q, hashA)
	}
}

func TestFilesKeepsAnEmptyListForATorrentWithoutMetadata(t *testing.T) {
	t.Parallel()

	c, _ := filesStub(t, [][]map[string]any{info("uploading", "/srv/downloads")}, []map[string]any{})

	got, err := c.Files(t.Context(), hashA, completed)
	if err != nil || len(got.Files) != 0 {
		t.Fatalf("Files = %+v, %v; want an empty list and no error", got, err)
	}
}

func TestFilesFailsUnlessTheTorrentStaysCompletedAtOneSavePath(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		infos [][]map[string]any
	}{
		{"not completed before the list", [][]map[string]any{info("moving", "/srv/downloads")}},
		{"not completed after the list", [][]map[string]any{info("uploading", "/srv/downloads"), info("moving", "/srv/downloads")}},
		{"moved between the reads", [][]map[string]any{info("uploading", "/srv/downloads/a"), info("uploading", "/srv/downloads/b")}},
		{"gone before the list", [][]map[string]any{{}}},
		{"gone after the list", [][]map[string]any{info("uploading", "/srv/downloads"), {}}},
		{"no save path", [][]map[string]any{info("uploading", "")}},
		{"another torrent before the list", [][]map[string]any{infoOf(hashB, "uploading", "/srv/downloads")}},
		{"another torrent after the list", [][]map[string]any{info("uploading", "/srv/downloads"), infoOf(hashB, "uploading", "/srv/downloads")}},
		{"no hash", [][]map[string]any{{{"state": "uploading", "save_path": "/srv/downloads"}}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			c, _ := filesStub(t, tc.infos, []map[string]any{{"name": "a.mkv", "size": 1, "priority": 1, "progress": 1}})

			_, err := c.Files(t.Context(), hashA, completed)
			wantReason(t, err, qbittorrent.InvalidResponse)
		})
	}
}

// qBittorrent answers a hybrid torrent with its current key whichever of its two keys was asked for.
func TestFilesAcceptsAProvenHybridAliasOfTheRequestedKey(t *testing.T) {
	t.Parallel()

	hybridV2 := hashB + strings.Repeat("1", 24) // 64 hex digits whose first 40 are hashB
	asked := hashB                              // the truncated v2 key, the other key of the hybrid whose current key is hashA

	cases := []struct {
		name    string
		answer  map[string]any
		wantErr bool
	}{
		{"proven alias", map[string]any{"hash": hashA, "infohash_v1": hashA, "infohash_v2": hybridV2}, false},
		{"hybrid of other keys", map[string]any{"hash": hashA, "infohash_v1": hashA, "infohash_v2": hashC + hybridV2[40:]}, true},
		{"no hybrid metadata", map[string]any{"hash": hashA}, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			tc.answer["state"], tc.answer["save_path"] = "uploading", "/srv/downloads"
			c, _ := filesStub(t, [][]map[string]any{{tc.answer}}, []map[string]any{})

			_, err := c.Files(t.Context(), asked, completed)
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("Files = %v, want success", err)
				}

				return
			}

			wantReason(t, err, qbittorrent.InvalidResponse)
		})
	}
}

func TestFilesRejectsUnusableResponses(t *testing.T) {
	t.Parallel()

	for name, files := range map[string]any{"null list": nil, "not a list": map[string]any{"name": "a"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			c, _ := filesStub(t, [][]map[string]any{info("uploading", "/srv/downloads")}, files)

			_, err := c.Files(t.Context(), hashA, completed)
			wantReason(t, err, qbittorrent.InvalidResponse)
		})
	}
}

func TestFilesUnknownTorrentIsAnInvalidResponse(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	mux.HandleFunc(torrentInfo, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, info("uploading", "/srv/downloads")) })
	mux.HandleFunc(torrentFiles, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })
	srv, _ := newStub(t, mux)

	_, err := newClient(t, srv.URL, "", "").Files(t.Context(), hashA, completed)
	wantReason(t, err, qbittorrent.InvalidResponse)
}

func TestFilesRetriesAfterForbidden(t *testing.T) {
	t.Parallel()

	auth := &sessions{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+login, auth.login)
	mux.HandleFunc(torrentInfo, func(w http.ResponseWriter, r *http.Request) {
		if !auth.valid(r) {
			w.WriteHeader(http.StatusForbidden)

			return
		}

		writeJSON(w, info("uploading", "/srv/downloads"))
	})
	mux.HandleFunc(torrentFiles, func(w http.ResponseWriter, r *http.Request) {
		if !auth.valid(r) {
			w.WriteHeader(http.StatusForbidden)

			return
		}

		writeJSON(w, []map[string]any{{"name": "a.mkv", "size": 1, "priority": 1, "progress": 1}})
	})
	srv, _ := newStub(t, mux)

	got, err := newClient(t, srv.URL, "admin", "secret").Files(t.Context(), hashA, completed)
	if err != nil || len(got.Files) != 1 {
		t.Fatalf("Files = %+v, %v; want one file", got, err)
	}

	if auth.count() != 1 {
		t.Fatalf("logins = %d, want 1", auth.count())
	}
}

// A poll holds the sync cursor for the whole request; reading files must not wait for it.
func TestFilesRunsWhileASyncIsInFlight(t *testing.T) {
	t.Parallel()

	syncing, release := make(chan struct{}), make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc(maindata, func(w http.ResponseWriter, _ *http.Request) {
		close(syncing)
		<-release
		writeJSON(w, map[string]any{"rid": 1, "full_update": true, "torrents": map[string]any{}})
	})
	mux.HandleFunc(torrentInfo, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, info("uploading", "/srv/downloads")) })
	mux.HandleFunc(torrentFiles, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, []map[string]any{}) })
	srv, _ := newStub(t, mux)
	client := newClient(t, srv.URL, "", "")

	var once sync.Once

	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock) // a failure must not leave the stub waiting; it runs before the stub closes

	syncDone := make(chan error, 1)
	go func() { _, err := client.Sync(t.Context()); syncDone <- err }()
	<-syncing

	filesDone := make(chan error, 1)
	go func() { _, err := client.Files(t.Context(), hashA, completed); filesDone <- err }()

	select {
	case err := <-filesDone:
		if err != nil {
			t.Fatalf("Files during Sync: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Files waited for the in-flight Sync")
	}

	unblock()

	if err := <-syncDone; err != nil {
		t.Fatalf("Sync: %v", err)
	}
}
