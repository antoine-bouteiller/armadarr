package torznab_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/torznab"
)

func TestListSelectsTorrentEnclosures(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `<rss><channel>
<item><title>NZB only</title><enclosure url="/only.nzb" type="application/x-nzb"/></item>
<item><title>Legacy torrent and NZB</title>
<enclosure url="/legacy"/><enclosure url="/mixed.nzb" type="application/x-nzb"/></item>
<item><title>Explicit torrent and legacy</title>
<enclosure url="/preferred.torrent" type="application/x-bittorrent"/><enclosure url="/fallback"/></item>
<item><title>Binary torrent</title><enclosure url="/binary.torrent" type="application/octet-stream"/></item>
</channel></rss>`)
	}))
	t.Cleanup(server.Close)
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	items, err := torznab.List(t.Context(), server.Client(), target)
	want := []string{"", "/legacy", "/preferred.torrent", "/binary.torrent"}
	if err != nil || len(items) != len(want) {
		t.Fatalf("List returned %d items, err=%v; want %d items", len(items), err, len(want))
	}
	for i, item := range items {
		if item.Enclosure != want[i] {
			t.Errorf("%s enclosure = %q, want %q", item.Title, item.Enclosure, want[i])
		}
	}
}
