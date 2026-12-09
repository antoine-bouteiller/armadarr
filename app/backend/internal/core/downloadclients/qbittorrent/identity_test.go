package qbittorrent_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	qb "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients/qbittorrent"
)

func TestTorrentIDUsesTheQueueConvention(t *testing.T) {
	v1Hash := strings.Repeat("ab", 20)
	v2Hash := strings.Repeat("cd", 32)
	for _, tc := range []struct {
		name, magnet, file string
		want               []string
	}{
		{"v1 magnet", "magnet:?xt=urn:btih:" + strings.ToUpper(v1Hash), "", []string{v1Hash}},
		{"hybrid magnet", "magnet:?xt=urn:btmh:1220" + v2Hash + "&xt=urn:btih:" + v1Hash, "", []string{v2Hash[:40], v1Hash}},
		{"base32 magnet", "magnet:?xt=urn:btih:ABCDEFGHIJKLMNOPQRSTUVWXYZ234567", "", []string{"00443214c74254b635cf84653a56d7c675be77df"}},
		{"metainfo", "", "d8:announce4:demo4:infod4:name4:demoee", []string{"0ef43e85b60f548b49a9d371937c5bc8ec9c376b"}},
		{"v2 metainfo", "", "d4:infod12:meta versioni2e4:name4:demoee", []string{"435c09297137ba5491975e3db391173be5a9d726"}},
		{"hybrid metainfo", "", "d4:infod12:meta versioni2e4:name4:demo6:pieces20:abcdefghijklmnopqrstee", []string{"0d4e9c151cc6442713e5ecca8c32c891502248b9", "1b7ea75317bfb0df576581f02ab49ddd4a431480"}},
		{"no info", "", "d4:name4:demoe", nil},
		{"truncated", "", "d4:infod4:name4:demoe", nil},
		{"bad magnet", "magnet:?xt=urn:btih:private-value", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ids, err := qb.TorrentIDs(downloadclients.Addition{Magnet: tc.magnet, TorrentFile: []byte(tc.file)})
			if !slices.Equal(ids, tc.want) || (err != nil) != (len(tc.want) == 0) {
				t.Fatalf("TorrentIDs = %q, %v; want %q", ids, err, tc.want)
			}
		})
	}
}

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
