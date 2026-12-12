package library_test

import (
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing"
	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tmdb"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/library"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func TestAddAndGetMovieOverviews(t *testing.T) {
	ctx := t.Context()
	pool, err := database.Open(ctx, dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var requests atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Query().Get("language") != "en-US" || !slices.Contains(strings.Split(r.URL.Query().Get("append_to_response"), ","), "translations") {
			t.Errorf("unexpected details request: %s", r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/movie/1":
			_, _ = io.WriteString(w, `{"title":"Dune","original_language":"en","overview":"EN","translations":{"translations":[{"iso_639_1":"en","iso_3166_1":"US","data":{"overview":"Older English"}},{"iso_639_1":"fr","iso_3166_1":"CA","data":{"overview":"CA"}},{"iso_639_1":"fr","iso_3166_1":"FR","data":{"overview":"FR"}}]}}`)
		case "/movie/2":
			_, _ = io.WriteString(w, `{"title":"Dune","original_language":"en","overview":"EN"}`)
		case "/movie/3":
			_, _ = io.WriteString(w, `{"title":"Dune","original_language":"en","overview":"EN","translations":{"translations":[{"iso_639_1":"fr","iso_3166_1":"FR","data":{"overview":""}},{"iso_639_1":"fr","iso_3166_1":"CA","data":{"overview":"CA"}}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(provider.Close)
	catalog := core.New(core.NewStore(pool), core.Dependencies{Metadata: core.NewTMDBMetadata(tmdb.New(provider.URL, "token"))})
	if err := catalog.UpdateLanguages(ctx, core.Languages{Native: "fr", Foreign: "en"}); err != nil {
		t.Fatal(err)
	}
	root, err := catalog.AddRootFolder(ctx, core.MediaMovie, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var profileID int32
	if err := pool.QueryRow(ctx, `INSERT INTO quality_profiles
		(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
		VALUES ('movie','Movies',true,'[]','',0,0,0,'movies') RETURNING id`).Scan(&profileID); err != nil {
		t.Fatal(err)
	}
	api := library.New(catalog, grabbing.New(pool, nil, nil, nil, nil))
	for _, tc := range []struct {
		id     int
		french string
	}{{1, "FR"}, {2, ""}, {3, "CA"}} {
		t.Run(strconv.Itoa(tc.id), func(t *testing.T) {
			before := requests.Load()
			id, err := catalog.Add(ctx, core.AddRequest{Kind: core.MediaMovie, TMDBID: tc.id, RootFolderID: root.ID, QualityProfileID: profileID})
			if err != nil {
				t.Fatal(err)
			}
			result, err := api.GetMovie(ctx, &pb.GetMovieRequest{Id: id})
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]string{"en": "EN"}
			if tc.french != "" {
				want["fr"] = tc.french
			}
			movie := result.GetMovie()
			if movie.GetSummary().GetTitle() != "Dune" || movie.GetOverview() != "EN" || !maps.Equal(movie.GetOverviews(), want) {
				t.Errorf("GetMovie = %v, want Dune with %v", movie, want)
			}
			var french string
			if err := pool.QueryRow(ctx, `SELECT overview FROM movie_overviews WHERE movie_id = $1 AND locale = 'fr'`, id).Scan(&french); err != nil || french != tc.french {
				t.Errorf("stored French overview = %q, %v, want %q", french, err, tc.french)
			}
			if calls := requests.Load() - before; calls != 1 {
				t.Errorf("details requests = %d, want 1", calls)
			}
		})
	}
}
