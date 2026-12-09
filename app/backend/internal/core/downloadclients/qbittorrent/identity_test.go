package qbittorrent_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	qb "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients/qbittorrent"
)

func TestPollDoesNotInferAnAliasFromInconsistentHashes(t *testing.T) {
	const v1Hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const v2Hash = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"rid":1,"full_update":true,"torrents":{
   "cccccccccccccccccccccccccccccccccccccccc":{"infohash_v1":%q,"infohash_v2":""},
   "dddddddddddddddddddddddddddddddddddddddd":{"infohash_v1":%q,"infohash_v2":%q},
   %q:{"infohash_v1":%q,"infohash_v2":%q}
  }}`, v1Hash, v1Hash, v2Hash, v2Hash[:40], v1Hash, v2Hash)
	}))
	t.Cleanup(stub.Close)
	session, err := (qb.Driver{}).Open(fmt.Appendf(nil, `{"url":%q}`, stub.URL), nil)
	if err != nil {
		t.Fatal(err)
	}
	items, err := session.Poll(t.Context())
	if err != nil || len(items) != 3 {
		t.Fatalf("poll: items=%v err=%v", items, err)
	}
	for _, item := range items {
		want := ""
		if item.ID == v2Hash[:40] {
			want = v1Hash
		}
		if item.AlternateID != want {
			t.Errorf("alias on %q = %q, want %q", item.ID, item.AlternateID, want)
		}
	}
}
