package qbittorrent

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	vendor "github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/qbittorrent"
)

func TestStatusMapping(t *testing.T) {
	cases := map[downloadclients.Status][]string{
		downloadclients.Downloading: {"downloading", "forcedDL", "metaDL", "forcedMetaDL"},
		downloadclients.Stalled:     {"stalledDL"},
		downloadclients.Queued:      {"queuedDL"},
		downloadclients.Paused:      {"pausedDL", "stoppedDL"},
		downloadclients.Checking:    {"checkingDL", "checkingUP", "checkingResumeData", "allocating", "moving"},
		downloadclients.Completed:   {"uploading", "forcedUP", "stalledUP", "queuedUP", "pausedUP", "stoppedUP"},
		downloadclients.Failed:      {"error", "missingFiles"},
		downloadclients.Unknown:     {"someFutureState", "", "DOWNLOADING"},
	}

	const hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	for want, states := range cases {
		for _, state := range states {
			t.Run(state, func(t *testing.T) {
				stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					fmt.Fprintf(w, `{"rid":1,"full_update":true,"torrents":{"%s":{"state":%q,"eta":8640000,"category":""}}}`, hash, state)
				}))
				t.Cleanup(stub.Close)
				session, err := (Driver{}).Open(fmt.Appendf(nil, `{"url":%q}`, stub.URL), nil)
				if err != nil {
					t.Fatal(err)
				}
				items, err := session.Poll(t.Context())
				if err != nil || len(items) != 1 || items[0].Status != want || items[0].ETA != 0 || items[0].Category != "" {
					t.Fatalf("Poll() = %+v, %v; want %v with no ETA or category", items, err, want)
				}
			})
		}
	}
}

func TestPollMergesTorrentDeltaIntoNormalizedQueue(t *testing.T) {
	const hashA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const hashB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	rids := make(chan string, 2)
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rid := r.URL.Query().Get("rid")
		select {
		case rids <- rid:
		default:
			t.Error("unexpected additional Poll request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch rid {
		case "0":
			fmt.Fprintf(w, `{"rid":1,"full_update":true,"torrents":{"%s":{"name":"Alpha","category":"movies","state":"downloading","error":"boom","content_path":"/d/n","progress":0.25,"size":100,"amount_left":75,"dlspeed":5,"upspeed":3,"num_complete":30,"num_seeds":4,"num_incomplete":12,"num_leechs":2,"eta":8640001,"added_on":1700000000},"%s":{"name":"Beta"}}}`, hashA, hashB)
		case "1":
			fmt.Fprintf(w, `{"rid":2,"torrents":{"%s":{"state":"stalledDL"}},"torrents_removed":["%s"]}`, hashA, hashB)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(stub.Close)
	session, err := (Driver{}).Open(fmt.Appendf(nil, `{"url":%q}`, stub.URL), nil)
	if err != nil {
		t.Fatal(err)
	}
	first, err := session.Poll(t.Context())
	if err != nil || len(first) != 2 {
		t.Fatalf("first Poll() = %v, %v; want two torrents", first, err)
	}
	want := downloadclients.Item{
		ID: hashA, Name: "Alpha", Category: "movies", Status: downloadclients.Stalled, Message: "boom",
		Progress: 0.25, SizeBytes: 100, RemainingBytes: 75, DownloadSpeed: 5, ETA: 8640001 * time.Second,
		UploadSpeed: 3, Seeders: 30, ConnectedSeeders: 4, Leechers: 12, ConnectedLeechers: 2,
		ContentPath: "/d/n", AddedAt: time.Unix(1700000000, 0),
	}
	got, err := session.Poll(t.Context())
	if err != nil || len(got) != 1 || got[0] != want {
		t.Fatalf("second Poll() = %+v, %v; want only %+v", got, err, want)
	}
	if first, second := <-rids, <-rids; first != "0" || second != "1" {
		t.Fatalf("rid sequence = %q, %q; want 0, 1", first, second)
	}
}

func TestTranslate(t *testing.T) {
	cases := map[vendor.ErrorReason]downloadclients.ErrorReason{
		vendor.Unreachable:     downloadclients.Unreachable,
		vendor.Unauthorized:    downloadclients.Unauthorized,
		vendor.InvalidResponse: downloadclients.InvalidResponse,
		vendor.Rejected:        downloadclients.Rejected,
		vendor.ErrorReason(99): downloadclients.InvalidResponse,
	}

	for input, want := range cases {
		cause := errors.New("cause")
		err := translate(&vendor.Error{Reason: input, Err: cause})

		var de *downloadclients.Error
		if !errors.As(err, &de) || de.Reason != want {
			t.Errorf("reason %v: got %v, want %v", input, err, want)
		}

		if !errors.Is(err, cause) {
			t.Errorf("reason %v: cause lost", input)
		}
	}

	if translate(nil) != nil {
		t.Error("nil must stay nil")
	}

	var de *downloadclients.Error
	if err := translate(errors.New("other")); !errors.As(err, &de) || de.Reason != downloadclients.Unreachable {
		t.Errorf("non-vendor error = %v", err)
	}
}

func TestOpen(t *testing.T) {
	good := `{"url":"http://localhost:8080","username":"admin"}`

	valid := []struct{ name, settings, secrets string }{
		{"with secrets", good, `{"password":"pw"}`},
		{"nil secrets", good, ""},
		{"null secrets", good, "null"},
		{"no username", `{"url":"https://host/qbt"}`, ""},
	}
	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			if s, err := (Driver{}).Open([]byte(tc.settings), []byte(tc.secrets)); err != nil || s == nil {
				t.Fatalf("Open = %v, %v", s, err)
			}
		})
	}

	invalid := []struct{ name, settings, secrets string }{
		{"nil settings", "", ""},
		{"malformed settings", `{`, ""},
		{"wrong type", `{"url":1}`, ""},
		{"empty url", `{"url":""}`, ""},
		{"relative url", `{"url":"/qbt"}`, ""},
		{"no host", `{"url":"http://"}`, ""},
		{"port without host", `{"url":"http://:8080"}`, ""},
		{"ftp scheme", `{"url":"ftp://host"}`, ""},
		{"credentials in url", `{"url":"http://u:p@host"}`, ""},
		{"malformed secrets", good, `{"password":`},
		{"wrong secrets type", good, `{"password":1}`},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			if s, err := (Driver{}).Open([]byte(tc.settings), []byte(tc.secrets)); err == nil || s != nil {
				t.Fatalf("Open = %v, %v, want error", s, err)
			}
		})
	}
}

func TestOpenErrorsDoNotLeakValues(t *testing.T) {
	_, err := (Driver{}).Open([]byte(`{"url":"http://u:topsecret@host"}`), []byte(`{"password":"hunter2"}`))
	if err == nil {
		t.Fatal("want error")
	}

	if msg := err.Error(); strings.Contains(msg, "topsecret") || strings.Contains(msg, "hunter2") {
		t.Fatalf("error leaks a value: %q", msg)
	}

	_, err = (Driver{}).Open([]byte(`{"url":"http://host"}`), []byte(`{"password":12345secret}`))
	if err == nil || strings.Contains(err.Error(), "12345secret") {
		t.Fatalf("secrets error = %v", err)
	}
}

func countingServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()

	var n atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { n.Add(1) }))
	t.Cleanup(srv.Close)

	return srv, &n
}

func TestOpenDoesNoIO(t *testing.T) {
	srv, hits := countingServer(t)

	if _, err := (Driver{}).Open([]byte(`{"url":"`+srv.URL+`","username":"u"}`), []byte(`{"password":"p"}`)); err != nil {
		t.Fatal(err)
	}

	if hits.Load() != 0 {
		t.Fatalf("Open sent %d requests", hits.Load())
	}
}

func TestActionsRejectInvalidIDsBeforeAnyRequest(t *testing.T) {
	srv, hits := countingServer(t)

	session, err := (Driver{}).Open([]byte(`{"url":"`+srv.URL+`"}`), nil)
	if err != nil {
		t.Fatal(err)
	}

	valid := strings.Repeat("a", 40)
	lists := [][]string{
		nil,
		{},
		{""},
		{"all"},
		{strings.Repeat("A", 40)},
		{strings.Repeat("a", 39)},
		{strings.Repeat("a", 41)},
		{strings.Repeat("g", 40)},
		{valid + "|" + valid},
		{valid, "all"},
		{valid + "\n"},
	}

	ctx := context.Background()

	for _, ids := range lists {
		for _, id := range ids {
			if id == valid {
				continue
			}

			if _, err := session.Files(ctx, id); !errors.Is(err, downloadclients.ErrInvalidItemID) {
				t.Errorf("files %q = %v", id, err)
			}
		}

		for name, err := range map[string]error{
			"pause":  session.Pause(ctx, ids),
			"resume": session.Resume(ctx, ids),
			"delete": session.Delete(ctx, ids, true),
		} {
			if !errors.Is(err, downloadclients.ErrInvalidItemID) {
				t.Errorf("%s %q = %v", name, ids, err)
			}
		}
	}

	if hits.Load() != 0 {
		t.Fatalf("invalid ids caused %d requests", hits.Load())
	}
}

func TestLiveItemsChecksLargeQueuesWithoutOversizedRequests(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.RequestURI) > 4096 {
			w.WriteHeader(http.StatusRequestURITooLong)
			return
		}
		if r.URL.Path != "/api/v2/torrents/info" {
			http.NotFound(w, r)
			return
		}
		var rows []string
		for hash := range strings.SplitSeq(r.URL.Query().Get("hashes"), "|") {
			rows = append(rows, fmt.Sprintf(`{"hash":%q,"state":"pausedDL","eta":8640000,"name":"N","category":"films","added_on":700}`, hash))
		}
		fmt.Fprintf(w, "[%s]", strings.Join(rows, ","))
	}))
	t.Cleanup(server.Close)
	opened, err := (Driver{}).Open(fmt.Appendf(nil, `{"url":%q}`, server.URL), nil)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for i := range 200 {
		ids = append(ids, fmt.Sprintf("%040x", i+1))
	}
	items, err := opened.(*session).LiveItems(t.Context(), ids)
	if err != nil || len(items) != len(ids) {
		t.Fatalf("live lookup returned %d of %d torrents: %v", len(items), len(ids), err)
	}
	for i, item := range items {
		if item.ID != ids[i] || item.Status != downloadclients.Paused || item.Name != "N" || item.Category != "films" || item.AddedAt.Unix() != 700 {
			t.Fatalf("live torrent %d = %+v", i, item)
		}
	}
}

func TestActionsAndPollReachClientAndTranslateFailures(t *testing.T) {
	hash := strings.Repeat("b", 40)
	var addStatus atomic.Int32
	addStatus.Store(http.StatusUnsupportedMediaType)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/app/webapiVersion":
			_, _ = w.Write([]byte("2.11.0"))
		case "/api/v2/sync/maindata":
			_, _ = w.Write([]byte(`{"rid":1,"full_update":true,"torrents":{"` + hash + `":{"name":"n","state":"pausedUP","eta":8640000}}}`))
		case "/api/v2/torrents/categories":
			_, _ = w.Write([]byte(`{"b":{},"a":{}}`))
		case "/api/v2/torrents/add":
			w.WriteHeader(int(addStatus.Load()))
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	t.Cleanup(srv.Close)

	session, err := (Driver{}).Open([]byte(`{"url":"`+srv.URL+`"}`), nil)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	items, err := session.Poll(ctx)
	if err != nil || len(items) != 1 || items[0].ID != hash || items[0].Status != downloadclients.Completed || items[0].ETA != 0 {
		t.Fatalf("Poll = %+v, %v", items, err)
	}

	if names, err := session.Categories(ctx); err != nil || len(names) != 2 || names[0] != "a" {
		t.Fatalf("Categories = %v, %v", names, err)
	}

	var failure *downloadclients.Error
	if err := session.Add(ctx, downloadclients.Addition{Magnet: "m"}); !errors.As(err, &failure) || failure.Reason != downloadclients.Rejected || !downloadclients.DefiniteAddRefusal(err) {
		t.Fatalf("invalid torrent: expected a definite refusal, got %v", err)
	}
	addStatus.Store(http.StatusConflict)
	if err := session.Add(ctx, downloadclients.Addition{Magnet: "m"}); !errors.Is(err, downloadclients.ErrUnconfirmedAdd) || downloadclients.DefiniteAddRefusal(err) {
		t.Fatalf("possible duplicate: expected a fresh poll to be required, got %v", err)
	}

	if err := session.Pause(ctx, []string{hash}); !errors.As(err, &failure) || failure.Reason != downloadclients.Unauthorized {
		t.Fatalf("Pause = %v", err)
	}
}
