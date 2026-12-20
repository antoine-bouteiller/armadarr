package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

func TestImportRequestsPlexScanOfCommittedMovie(t *testing.T) {
	server := newImportServer(t, "movie")
	movie, dir := server.movie(t, "Sundial", 123, "en")
	var scans atomic.Int32
	plex := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/library/sections":
			fmt.Fprintf(w, `{"MediaContainer":{"Directory":[{"key":"8","type":"movie","Location":[{"path":%q}]}]}}`, server.root)
		case "/library/sections/8/refresh":
			var committed bool
			if err := server.row(`SELECT EXISTS(SELECT FROM media_files WHERE movie_id=$1)`, movie).Scan(&committed); err != nil || !committed || r.URL.Query().Get("path") != dir {
				t.Errorf("scan %s, committed=%v: %v", r.URL, committed, err)
			}
			scans.Add(1)
		default:
			t.Errorf("unexpected Plex call: %s", r.URL)
		}
	}))
	t.Cleanup(plex.Close)
	cipher, err := secrets.New([]byte(testEncryptionKey))
	if err != nil {
		t.Fatal(err)
	}
	link := fmt.Sprintf(`{"client_identifier":"client","account_token":"account","server":{"machine_identifier":"server","url":%q,"token":"S"},"user":{"uuid":"owner"}}`, plex.URL)
	server.exec(`INSERT INTO settings VALUES ('plex.link',$1)`, cipher.Seal([]byte(link), "settings.value:plex.link"))
	const stem = "Sundial.2020.1080p.BluRay.x264-GRP"
	makeImportMP4(t, filepath.Join(server.downloads, stem+".mp4"))
	server.torrent(t, testHash, stem, "movies", "uploading", stem+".mp4")
	server.enable(t)
	server.wait(t, "Plex scan recorded after the import", func() bool {
		var recorded bool
		err := server.row(`SELECT EXISTS(SELECT FROM plex_items WHERE movie_id=$1 AND path=$2)`, movie, dir).Scan(&recorded)
		if err != nil {
			t.Fatal(err)
		}
		return recorded
	})
	if got := scans.Load(); got != 1 {
		t.Fatalf("scan count=%d", got)
	}
}
