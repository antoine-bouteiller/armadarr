package qbittorrent_test

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/qbittorrent"
)

const (
	apiVersion = "/api/v2/app/webapiVersion"
	add        = "/api/v2/torrents/add"
)

func versionStub(t *testing.T, version string) (string, *recorder) {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc(apiVersion, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(version)) })
	mux.HandleFunc("/api/v2/torrents/", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("Ok.")) })
	srv, rec := newStub(t, mux)

	return srv.URL, rec
}

func TestPauseAndResumeFollowTheWebAPIVersion(t *testing.T) {
	t.Parallel()

	cases := []struct {
		version      string
		pause, start string
	}{
		{"2.11.0", "/api/v2/torrents/stop", "/api/v2/torrents/start"},
		{"2.11.4", "/api/v2/torrents/stop", "/api/v2/torrents/start"},
		{"3.0.0", "/api/v2/torrents/stop", "/api/v2/torrents/start"},
		{"2.10.4", "/api/v2/torrents/pause", "/api/v2/torrents/resume"},
		{"2.9", "/api/v2/torrents/pause", "/api/v2/torrents/resume"},
	}

	for _, tc := range cases {
		t.Run(tc.version, func(t *testing.T) {
			t.Parallel()

			base, rec := versionStub(t, tc.version)
			client := newClient(t, base, "", "")

			if err := client.Pause(t.Context(), []string{hashA, hashB}); err != nil {
				t.Fatalf("Pause: %v", err)
			}

			if err := client.Resume(t.Context(), []string{hashA}); err != nil {
				t.Fatalf("Resume: %v", err)
			}

			if got := rec.count(apiVersion); got != 1 {
				t.Fatalf("webapiVersion requests = %d, want 1 (cached)", got)
			}

			pause, start := rec.last(tc.pause), rec.last(tc.start)
			if pause.Method != http.MethodPost || pause.Form.Get("hashes") != hashA+"|"+hashB {
				t.Fatalf("pause request = %+v", pause)
			}

			if start.Method != http.MethodPost || start.Form.Get("hashes") != hashA {
				t.Fatalf("resume request = %+v", start)
			}
		})
	}
}

func TestVersionIsNotCachedWhenItFails(t *testing.T) {
	t.Parallel()

	var fail atomic.Bool

	fail.Store(true)
	mux := http.NewServeMux()
	mux.HandleFunc(apiVersion, func(w http.ResponseWriter, _ *http.Request) {
		if fail.Load() {
			_, _ = w.Write([]byte("<html>"))

			return
		}

		_, _ = w.Write([]byte("2.11.0"))
	})
	mux.HandleFunc("/api/v2/torrents/stop", func(http.ResponseWriter, *http.Request) {})
	srv, rec := newStub(t, mux)
	client := newClient(t, srv.URL, "", "")

	err := client.Pause(t.Context(), []string{hashA})
	wantReason(t, err, qbittorrent.InvalidResponse)

	if rec.count("/api/v2/torrents/stop") != 0 {
		t.Fatal("pause was sent without a known version")
	}

	fail.Store(false)

	if err := client.Pause(t.Context(), []string{hashA}); err != nil {
		t.Fatalf("Pause after recovery: %v", err)
	}
	if got := rec.last("/api/v2/torrents/stop"); got.Method != http.MethodPost || got.Form.Get("hashes") != hashA {
		t.Fatalf("pause after recovery did not stop the requested hash: %+v", got)
	}
}

func TestDeleteSendsHashesAndDeleteFiles(t *testing.T) {
	t.Parallel()

	base, rec := versionStub(t, "2.11.0")
	c := newClient(t, base, "", "")

	for _, deleteFiles := range []bool{true, false} {
		if err := c.Delete(t.Context(), []string{hashA, hashC}, deleteFiles); err != nil {
			t.Fatalf("Delete: %v", err)
		}

		req := rec.last("/api/v2/torrents/delete")
		want := "false"

		if deleteFiles {
			want = "true"
		}

		if req.Method != http.MethodPost || req.Form.Get("hashes") != hashA+"|"+hashC || req.Form.Get("deleteFiles") != want {
			t.Fatalf("delete request = %+v, want deleteFiles=%s", req, want)
		}
	}

	if rec.count(apiVersion) != 0 {
		t.Fatal("Delete read the WebAPI version")
	}
}

func TestDeleteRetriesAfterForbidden(t *testing.T) {
	t.Parallel()

	sessions := &sessions{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+login, sessions.login)
	mux.HandleFunc("/api/v2/torrents/delete", func(w http.ResponseWriter, _ *http.Request) {
		if sessions.count() < 2 {
			w.WriteHeader(http.StatusForbidden)

			return
		}

		_, _ = w.Write([]byte("Ok."))
	})
	srv, rec := newStub(t, mux)

	if err := newClient(t, srv.URL, "admin", "pw").Delete(t.Context(), []string{hashA}, true); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	deletes := 0

	for _, req := range rec.all() {
		if req.Path != "/api/v2/torrents/delete" {
			continue
		}

		deletes++

		if req.Form.Get("hashes") != hashA || req.Form.Get("deleteFiles") != "true" {
			t.Fatalf("attempt %d lost its body: %v", deletes, req.Form)
		}
	}

	if deletes != 2 || sessions.count() != 2 {
		t.Fatalf("deletes = %d, logins = %d, want 2 and 2", deletes, sessions.count())
	}
}

func TestAddMagnetSendsURLsAndCategory(t *testing.T) {
	t.Parallel()

	base, rec := versionStub(t, "2.11.0")
	magnet := "magnet:?xt=urn:btih:" + hashA

	err := newClient(t, base, "", "").Add(t.Context(), qbittorrent.Addition{Magnet: magnet, Category: "movies"})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}

	req := rec.last(add)
	if req.Method != http.MethodPost || req.Form.Get("urls") != magnet || req.Form.Get("category") != "movies" || len(req.Files) != 0 {
		t.Fatalf("add request = %+v", req)
	}
}

func TestAddFileSendsOneTorrentPart(t *testing.T) {
	t.Parallel()

	base, rec := versionStub(t, "2.11.0")
	content := []byte("d4:infod4:name1:xee")

	err := newClient(t, base, "", "").Add(t.Context(), qbittorrent.Addition{TorrentFile: content})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}

	req := rec.last(add)
	if req.Method != http.MethodPost || req.FileParts != 1 || string(req.Files["torrents"]) != string(content) {
		t.Fatalf("expected one torrents part in POST: method %s, parts %d, files %v", req.Method, req.FileParts, req.Files)
	}

	if _, ok := req.Form["category"]; ok {
		t.Fatalf("category sent: %v", req.Form)
	}

	if _, ok := req.Form["urls"]; ok {
		t.Fatalf("urls sent: %v", req.Form)
	}
}

func TestAddOutcomeByResponse(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		status int
		body   string
		reason qbittorrent.ErrorReason // 0 means success
	}{
		{"unsupported media", http.StatusUnsupportedMediaType, "", qbittorrent.Rejected},
		{"conflict", http.StatusConflict, "", qbittorrent.Rejected},
		{"legacy failure", http.StatusOK, "Fails.", qbittorrent.Rejected},
		{"ok", http.StatusOK, "Ok.", 0},
		{"accepted", http.StatusAccepted, "", 0},
		{"server error", http.StatusInternalServerError, "oops", qbittorrent.InvalidResponse},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			mux := http.NewServeMux()
			mux.HandleFunc(add, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			srv, _ := newStub(t, mux)

			err := newClient(t, srv.URL, "", "").Add(t.Context(), qbittorrent.Addition{Magnet: "magnet:?xt=urn:btih:" + hashA})
			if tc.reason == 0 {
				if err != nil {
					t.Fatalf("Add: %v", err)
				}

				return
			}

			wantReason(t, err, tc.reason)
		})
	}
}

func TestCategoriesReturnsSortedNames(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	mux.HandleFunc(categories, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{
			"tv":     map[string]any{"name": "tv", "savePath": "/tv"},
			"movies": map[string]any{"name": "movies", "savePath": "/movies"},
		})
	})
	srv, rec := newStub(t, mux)

	got, err := newClient(t, srv.URL, "", "").Categories(t.Context())
	if err != nil {
		t.Fatalf("Categories: %v", err)
	}

	if !slices.Equal(got, []string{"movies", "tv"}) {
		t.Fatalf("categories = %v", got)
	}

	if req := rec.last(categories); req.Method != http.MethodGet {
		t.Fatalf("method = %s", req.Method)
	}
}

func TestCategoriesRejectsNonObjectBody(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	mux.HandleFunc(categories, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`["tv"]`)) })
	srv, _ := newStub(t, mux)

	_, err := newClient(t, srv.URL, "", "").Categories(t.Context())
	wantReason(t, err, qbittorrent.InvalidResponse)
}

func TestUnconfirmedAddReceiptIsNotEvidenceOfOwnership(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"empty 200", http.StatusOK, ""},
		{"asynchronous 202", http.StatusAccepted, ""},
		{"explicitly no new torrents", http.StatusOK, `{"added_torrent_ids":[]}`},
		{"not a torrent ID", http.StatusOK, `{"added_torrent_ids":["not-a-hash"]}`},
		{"multiple IDs for one submitted torrent", http.StatusOK, `{"added_torrent_ids":["` + hashA + `","` + hashB + `"]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, _ := newStub(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			id, err := newClient(t, server.URL, "", "").AddIdentified(t.Context(), qbittorrent.Addition{Magnet: "magnet:?xt=urn:btih:" + hashA})
			if !errors.Is(err, qbittorrent.ErrUnconfirmedAdd) || id != "" {
				t.Fatalf("unconfirmed response gave id=%q err=%v", id, err)
			}
		})
	}
}
