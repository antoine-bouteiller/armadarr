package main

import (
	"net/http"
	"slices"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

func TestSearchGlobalRanksOnlyTheFirstProviderPage(t *testing.T) {
	var calls atomic.Int32
	provider := func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/3/search/multi" || r.URL.RawQuery != "language=fr-FR&page=1&query=dune" {
			t.Errorf("unexpected provider call: %s", r.URL)
		}
		_, _ = w.Write([]byte(`{"total_pages":2,"results":[{"media_type":"tv","id":7},{"media_type":"person","id":7,"name":"Ana","profile_path":"/ana"},{"media_type":"movie","id":18},{"media_type":"tv","id":81},{"media_type":"movie","id":7,"title":"Dune","release_date":"2021-01-01","poster_path":"/dune"}]}`))
	}
	fixture := newRequestFixture(t, provider, nil, nil)
	fixture.catalogMovie(7)
	fixture.catalogMovie(33)
	fixture.catalogSeries(81)
	fixture.sql(`INSERT INTO settings VALUES ('library.languages','{"native":"en","foreign":"fr"}')`)
	for index, public := range []bool{true, false} {
		client, _ := fixture.clients(public, "ana@example.com")
		blank, err := client.SearchGlobal(t.Context(), &pb.SearchGlobalRequest{Query: " \n\t "})
		if err != nil || len(blank.GetRows()) != 0 || calls.Load() != int32(index) {
			t.Fatalf("blank search = %v, %v; calls=%d", blank, err, calls.Load())
		}
		res, err := client.SearchGlobal(t.Context(), &pb.SearchGlobalRequest{Query: "dune"})
		rows := res.GetRows()
		if err != nil || !slices.Equal(searchKeys(rows), []searchKey{{searchSeries, 81}, {searchMovie, 7}, {searchSeries, 7}, {searchPerson, 7}, {searchMovie, 18}}) {
			t.Fatalf("search = %v, %v", res, err)
		}
		if !rows[0].GetInLibrary() || !rows[1].GetInLibrary() || rows[2].GetInLibrary() || rows[3].GetInLibrary() || rows[4].GetInLibrary() ||
			rows[1].GetName() != "Dune" || rows[1].GetYear() != 2021 || rows[1].GetImagePath() != "/dune" || rows[3].GetName() != "Ana" || rows[3].GetImagePath() != "/ana" || calls.Load() != int32(index+1) {
			t.Fatalf("search annotation = %v; calls=%d", rows, calls.Load())
		}
	}
}

func TestRequestSearchIsMountedPrivately(t *testing.T) {
	app := start(t, dbtest.New(t))
	waitHealthy(t, app.health, app.done)
	api := armadarrv1connect.NewRequestServiceClient(profileClient(app))
	if _, err := api.SearchGlobal(t.Context(), &pb.SearchGlobalRequest{}); err != nil {
		t.Fatalf("blank search on the private listener: code=%v, %v", connect.CodeOf(err), err)
	}
}

const (
	searchMovie  = pb.SearchKind_SEARCH_KIND_MOVIE
	searchSeries = pb.SearchKind_SEARCH_KIND_SERIES
	searchPerson = pb.SearchKind_SEARCH_KIND_PERSON
)

type searchKey struct {
	kind pb.SearchKind
	id   int32
}

func searchKeys(rows []*pb.SearchRow) []searchKey {
	keys := make([]searchKey, 0, len(rows))
	for _, row := range rows {
		keys = append(keys, searchKey{row.GetKind(), row.GetTmdbId()})
	}
	return keys
}

func TestListPersonTitlesDeduplicatesAndRanksNonAdultCredits(t *testing.T) {
	var calls atomic.Int32
	fixture := newRequestFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/3/person/7" || r.URL.RawQuery != "append_to_response=combined_credits&language=fr-FR" {
			t.Errorf("unexpected person call: %s", r.URL)
		}
		_, _ = w.Write([]byte(`{"name":"Ana Ruiz","combined_credits":{
			"cast":[{"media_type":"movie","id":9,"popularity":5,"title":"First Nine"},{"media_type":"tv","id":9,"popularity":30}],
			"crew":[{"media_type":"movie","id":9,"popularity":45,"title":"Duplicate Nine"},{"media_type":"movie","id":6,"popularity":50,"adult":true},{"media_type":"movie","id":5,"popularity":30},{"media_type":"movie","id":7,"popularity":1}]}}`))
	}, nil, nil)
	fixture.catalogMovie(7)
	fixture.sql(`INSERT INTO settings VALUES ('library.languages','{"native":"en","foreign":"fr"}')`)
	for index, public := range []bool{true, false} {
		client, _ := fixture.clients(public, anaLogin)
		res, err := client.ListPersonTitles(t.Context(), &pb.ListPersonTitlesRequest{PersonId: 7})
		rows := res.GetTitles()
		if err != nil || res.GetName() != "Ana Ruiz" || !slices.Equal(searchKeys(rows), []searchKey{{searchMovie, 7}, {searchSeries, 9}, {searchMovie, 5}, {searchMovie, 9}}) {
			t.Fatalf("person credits = %v, %v", res, err)
		}
		if !rows[0].GetInLibrary() || rows[3].GetName() != "First Nine" || calls.Load() != int32(index+1) {
			t.Fatalf("person credit annotation = %v; calls=%d", rows, calls.Load())
		}
	}
}
