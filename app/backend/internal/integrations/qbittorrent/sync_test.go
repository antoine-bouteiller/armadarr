package qbittorrent_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/qbittorrent"
)

const maindata = "/api/v2/sync/maindata"

func torrentA() map[string]any {
	return map[string]any{
		"name": "Alpha", "category": "tv", "state": "downloading", "error": "boom",
		"progress": 0.25, "size": 1000, "amount_left": 750, "dlspeed": 42, "upspeed": 7, "eta": 18,
		"num_complete": 30, "num_seeds": 4, "num_incomplete": 12, "num_leechs": 2,
		"content_path": "/data/Alpha", "added_on": 1700000000,
		"ignored_vendor_field": "x",
	}
}

func torrentB() map[string]any {
	return map[string]any{"name": "Beta", "state": "pausedDL", "size": 5, "eta": 8640000}
}

func TestSyncDecodesFullUpdate(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	mux.HandleFunc(maindata, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{
			"rid": 1, "full_update": true,
			"torrents": map[string]any{hashB: torrentB(), hashA: torrentA()},
		})
	})
	srv, _ := newStub(t, mux)

	got, err := newClient(t, srv.URL, "", "").Sync(t.Context())
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}

	want := []qbittorrent.Torrent{
		{
			Hash: hashA, Name: "Alpha", Category: "tv", State: "downloading", Error: "boom",
			Progress: 0.25, Size: 1000, AmountLeft: 750, DLSpeed: 42, UpSpeed: 7, ETA: 18,
			NumComplete: 30, NumSeeds: 4, NumIncomplete: 12, NumLeechs: 2,
			ContentPath: "/data/Alpha", AddedOn: 1700000000,
		},
		{Hash: hashB, Name: "Beta", State: "pausedDL", Size: 5, ETA: 8640000},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("torrents =\n%+v\nwant\n%+v", got, want)
	}
}

func TestSyncMergesDeltaOverStoredTorrents(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32

	mux := http.NewServeMux()
	mux.HandleFunc(maindata, func(w http.ResponseWriter, _ *http.Request) {
		switch calls.Add(1) {
		case 1:
			writeJSON(w, map[string]any{
				"rid": 1, "full_update": true,
				"torrents": map[string]any{hashA: torrentA(), hashB: torrentB()},
			})
		case 2:
			writeJSON(w, map[string]any{
				"rid":              2,
				"torrents":         map[string]any{hashA: map[string]any{"state": "stalledDL"}, hashC: map[string]any{"name": "Gamma"}},
				"torrents_removed": []string{hashB},
			})
		default:
			writeJSON(w, map[string]any{"rid": 3})
		}
	})
	srv, rec := newStub(t, mux)
	client := newClient(t, srv.URL, "", "")

	if _, err := client.Sync(t.Context()); err != nil {
		t.Fatalf("first Sync: %v", err)
	}

	got, err := client.Sync(t.Context())
	if err != nil {
		t.Fatalf("second Sync: %v", err)
	}

	wantA := qbittorrent.Torrent{
		Hash: hashA, Name: "Alpha", Category: "tv", State: "stalledDL", Error: "boom",
		Progress: 0.25, Size: 1000, AmountLeft: 750, DLSpeed: 42, UpSpeed: 7, ETA: 18,
		NumComplete: 30, NumSeeds: 4, NumIncomplete: 12, NumLeechs: 2,
		ContentPath: "/data/Alpha", AddedOn: 1700000000,
	}
	want := []qbittorrent.Torrent{wantA, {Hash: hashC, Name: "Gamma"}}

	if !slices.Equal(got, want) {
		t.Fatalf("torrents =\n%+v\nwant\n%+v", got, want)
	}

	got, err = client.Sync(t.Context())
	if err != nil {
		t.Fatalf("third Sync: %v", err)
	}

	if !slices.Equal(got, want) {
		t.Fatalf("empty delta changed the list: %+v", got)
	}

	var rids []string
	for _, r := range rec.all() {
		rids = append(rids, r.Query.Get("rid"))
	}

	if !slices.Equal(rids, []string{"0", "1", "2"}) {
		t.Fatalf("rids = %v, want [0 1 2]", rids)
	}
}

func TestSyncFullUpdateReplacesStoredTorrents(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32

	mux := http.NewServeMux()
	mux.HandleFunc(maindata, func(w http.ResponseWriter, _ *http.Request) {
		rid := calls.Add(1)
		torrents := map[string]any{hashA: torrentA(), hashB: torrentB()}
		if rid > 1 {
			torrents = map[string]any{hashA: map[string]any{"name": "new Alpha"}}
		}
		writeJSON(w, map[string]any{"rid": rid, "full_update": true, "torrents": torrents})
	})
	srv, _ := newStub(t, mux)
	client := newClient(t, srv.URL, "", "")

	if _, err := client.Sync(t.Context()); err != nil {
		t.Fatalf("first Sync: %v", err)
	}

	got, err := client.Sync(t.Context())
	if err != nil {
		t.Fatalf("second Sync: %v", err)
	}

	if want := []qbittorrent.Torrent{{Hash: hashA, Name: "new Alpha"}}; !slices.Equal(got, want) {
		t.Fatalf("torrents = %+v, want %+v", got, want)
	}
}

func TestSyncFailureResetsRid(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		fail   http.HandlerFunc
		reason qbittorrent.ErrorReason
	}{
		{"server error", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }, qbittorrent.InvalidResponse},
		{"malformed json", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"rid":`)) }, qbittorrent.InvalidResponse},
		{"null body", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`null`)) }, qbittorrent.InvalidResponse},
		{"missing rid", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"full_update":true}`)) }, qbittorrent.InvalidResponse},
		{"negative rid", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"rid":-1}`)) }, qbittorrent.InvalidResponse},
		{"null torrent", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"rid":8,"torrents":{"` + hashA + `":null}}`))
		}, qbittorrent.InvalidResponse},
		{"trailing JSON", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"rid":8}{"rid":9}`)) }, qbittorrent.InvalidResponse},
		{"not json", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`<html>`)) }, qbittorrent.InvalidResponse},
		{"forbidden without login", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }, qbittorrent.Unauthorized},
		{"dropped connection", func(w http.ResponseWriter, _ *http.Request) {
			hj, _ := w.(http.Hijacker)
			conn, _, _ := hj.Hijack()
			_ = conn.Close()
		}, qbittorrent.Unreachable},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var (
				calls     atomic.Int32
				recovered atomic.Bool
			)

			mux := http.NewServeMux()
			mux.HandleFunc(maindata, func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)

				switch {
				case n == 1:
					writeJSON(w, map[string]any{
						"rid": 7, "full_update": true,
						"torrents": map[string]any{hashA: torrentA()},
					})
				case !recovered.Load():
					// The transport may repeat a GET on a dropped connection, so keep failing.
					tc.fail(w, r)
				default:
					writeJSON(w, map[string]any{
						"rid": 1, "full_update": true,
						"torrents": map[string]any{hashB: torrentB()},
					})
				}
			})
			srv, rec := newStub(t, mux)
			client := newClient(t, srv.URL, "", "")

			if _, err := client.Sync(t.Context()); err != nil {
				t.Fatalf("first Sync: %v", err)
			}

			_, err := client.Sync(t.Context())
			if err == nil {
				t.Fatal("second Sync succeeded")
			}

			wantReason(t, err, tc.reason)
			recovered.Store(true)

			got, err := client.Sync(t.Context())
			if err != nil {
				t.Fatalf("third Sync: %v", err)
			}

			if len(got) != 1 || got[0].Hash != hashB {
				t.Fatalf("torrents after recovery = %+v, want only %s", got, hashB)
			}

			reqs := rec.all()
			if rid := reqs[len(reqs)-1].Query.Get("rid"); rid != "0" {
				t.Fatalf("request after failure sent rid=%s, want 0", rid)
			}
		})
	}
}

func TestSyncUnreachable(t *testing.T) {
	t.Parallel()

	srv, _ := newStub(t, http.NotFoundHandler())
	c := newClient(t, srv.URL, "", "")
	srv.Close()

	_, err := c.Sync(t.Context())
	wantReason(t, err, qbittorrent.Unreachable)
}

func TestSyncHonoursContext(t *testing.T) {
	t.Parallel()

	srv, _ := newStub(t, http.NotFoundHandler())
	c := newClient(t, srv.URL, "", "")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := c.Sync(ctx)
	wantReason(t, err, qbittorrent.Unreachable)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want it to wrap context.Canceled", err)
	}
}

func TestSyncDropsV1KeyWhenHybridTorrentChangesKey(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc(maindata, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("rid") {
		case "0":
			writeJSON(w, map[string]any{"rid": 1, "full_update": true, "torrents": map[string]any{hashA: torrentA()}})
		case "1":
			writeJSON(w, map[string]any{"rid": 2, "torrents": map[string]any{hashB: map[string]any{
				"name": "Alpha", "infohash_v1": hashA, "infohash_v2": hashB + "123456789012345678901234",
			}}})
		default:
			writeJSON(w, map[string]any{"rid": 3})
		}
	})
	srv, _ := newStub(t, mux)
	client := newClient(t, srv.URL, "", "")
	for _, want := range []string{hashA, hashB, hashB} {
		got, err := client.Sync(t.Context())
		if err != nil || len(got) != 1 || got[0].Hash != want {
			t.Fatalf("Sync = %+v, %v; want only %s", got, err, want)
		}
	}
}
