package tvdb_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tvdb"
)

func TestEpisodesPaginateWithSharedLoginAndRetryUnauthorizedOnce(t *testing.T) {
	var logins, rejected atomic.Int32
	var revoke, deny atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v4/login":
			var body map[string]string
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil || body["apikey"] != "k-test" || body["pin"] != "p-test" {
				t.Errorf("unexpected login: %s %v", r.Method, body)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			fmt.Fprintf(w, `{"status":"success","data":{"token":"token-%d"}}`, logins.Add(1))
		case "/v4/series/17/episodes/official/eng":
			if r.Method != http.MethodGet || deny.Load() || (revoke.Load() && logins.Load() < 2) || r.Header.Get("Authorization") != fmt.Sprintf("Bearer token-%d", logins.Load()) {
				rejected.Add(1)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			switch r.URL.Query().Get("page") {
			case "0":
				fmt.Fprint(w, `{"data":{"episodes":[{"id":1,"seasonNumber":0}]},"links":{"next":"/v4/series/17/episodes/official/eng?page=1"}}`)
			case "1":
				fmt.Fprint(w, `{"data":{"episodes":[{"id":2,"seasonNumber":1}]},"links":{"next":"/v4/series/17/episodes/official/eng?page=2"}}`)
			case "2":
				fmt.Fprint(w, `{"data":{"episodes":[{"id":3,"seasonNumber":2}]},"links":{"next":null}}`)
			default:
				t.Errorf("unexpected page: %s", r.URL.RawQuery)
				w.WriteHeader(http.StatusBadRequest)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(provider.Close)
	client := tvdb.New(provider.URL+"/v4", "k-test", "p-test")
	checkEpisodes := func() {
		episodes, err := client.Episodes(t.Context(), 17, "eng")
		var ids []int
		for _, episode := range episodes {
			ids = append(ids, episode.ID)
		}
		if err != nil || !slices.Equal(ids, []int{1, 2, 3}) {
			t.Errorf("episodes: ids %v, err %v", ids, err)
		}
	}
	var wg sync.WaitGroup
	wg.Go(checkEpisodes)
	wg.Go(checkEpisodes)
	wg.Wait()
	if got := logins.Load(); got != 1 {
		t.Fatalf("concurrent calls logged in %d times", got)
	}
	revoke.Store(true)
	checkEpisodes()
	if got := logins.Load(); got != 2 {
		t.Fatalf("revocation led to %d total logins", got)
	}
	deny.Store(true)
	if _, err := client.Episodes(t.Context(), 17, "eng"); err == nil {
		t.Fatal("expected persistent 401 to fail")
	}
	if got := logins.Load(); got != 3 || rejected.Load() != 3 {
		t.Fatalf("after persistent 401: %d logins, %d rejected requests", got, rejected.Load())
	}
}
