package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

func TestPrivateServerReportsChallengedTorznabFeed(t *testing.T) {
	var calls atomic.Int32
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("cf-mitigated", "challenge")
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(feed.Close)
	app := start(t, dbtest.NewUnmigrated(t))
	waitHealthy(t, app.health, app.done)
	client := connect.NewClient(connecthttp.NewTransport(http.DefaultClient, "http://"+app.listeners[0]+"/api"))
	api := armadarrv1connect.NewIndexerServiceClient(client)
	created, err := api.CreateTorznabIndexer(t.Context(), &pb.CreateTorznabIndexerRequest{Name: "Local feed", Settings: &pb.TorznabSettings{Url: feed.URL}})
	if err != nil {
		t.Fatal(err)
	}
	tested, err := api.TestIndexer(t.Context(), &pb.TestIndexerRequest{Id: created.GetIndexer().GetId()})
	if err != nil || tested.GetFailure() != pb.IndexerFailure_INDEXER_FAILURE_BLOCKED || calls.Load() != 1 {
		t.Fatalf("test returned %v, %v; feed calls = %d", tested, err, calls.Load())
	}
	taskList, err := armadarrv1connect.NewTaskServiceClient(client).ListTasks(t.Context(), &pb.ListTasksRequest{})
	if err != nil {
		t.Fatal(err)
	}
	prune := false
	for _, task := range taskList.GetTasks() {
		switch task.GetName() {
		case "indexers.prune":
			prune = true
		case "rss.sync":
			t.Fatal("RSS scheduled without a production evaluator")
		}
	}
	if !prune {
		t.Fatal("indexer history retention not scheduled")
	}
}

func TestChallengedIndexerRequestsReachTheConfiguredByparr(t *testing.T) {
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("cf-mitigated", "challenge")
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(feed.Close)
	budgets := make(chan float64, 4)
	solver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var command struct {
			MaxTimeout float64 `json:"maxTimeout"`
		}
		_ = json.NewDecoder(r.Body).Decode(&command)
		budgets <- command.MaxTimeout
		w.WriteHeader(http.StatusRequestTimeout)
	}))
	t.Cleanup(solver.Close)
	app := startWithEnv(t, dbtest.NewUnmigrated(t), unavailableGuide, map[string]string{
		"BYPARR_API_URL":             solver.URL,
		"BYPARR_MAX_TIMEOUT_SECONDS": "35",
	})
	waitHealthy(t, app.health, app.done)
	api := armadarrv1connect.NewIndexerServiceClient(connect.NewClient(connecthttp.NewTransport(http.DefaultClient, "http://"+app.listeners[0]+"/api")))

	reached := func(what string) bool {
		t.Helper()
		select {
		case budget := <-budgets:
			if budget != 35000 {
				t.Fatalf("%s sent maxTimeout %v", what, budget)
			}
			return true
		default:
			return false
		}
	}
	test := func(id int32) {
		t.Helper()
		tested, err := api.TestIndexer(t.Context(), &pb.TestIndexerRequest{Id: id})
		if err != nil || tested.GetFailure() != pb.IndexerFailure_INDEXER_FAILURE_BLOCKED {
			t.Fatalf("test returned %v, %v", tested, err)
		}
	}
	categories := func(useByparr bool) {
		t.Helper()
		request := &pb.GetTorznabCategoriesRequest{Url: feed.URL, Credential: &pb.GetTorznabCategoriesRequest_ApiKey{ApiKey: "key"}, UseByparr: useByparr}
		if _, err := api.GetTorznabCategories(t.Context(), request); err == nil {
			t.Fatal("categories of a challenged feed loaded")
		}
	}

	created, err := api.CreateTorznabIndexer(t.Context(), &pb.CreateTorznabIndexerRequest{Name: "Challenged feed", Settings: &pb.TorznabSettings{Url: feed.URL}, ApiKey: new("key")})
	if err != nil {
		t.Fatal(err)
	}
	id := created.GetIndexer().GetId()
	test(id)
	if reached("feed without the switch") {
		t.Fatal("feed without the switch reached Byparr")
	}
	categories(false)
	if reached("categories without the switch") {
		t.Fatal("categories without the switch reached Byparr")
	}

	settings := &pb.IndexerSettings{Kind: &pb.IndexerSettings_Torznab{Torznab: &pb.TorznabSettings{Url: feed.URL, UseByparr: true}}}
	if _, err := api.UpdateIndexer(t.Context(), &pb.UpdateIndexerRequest{Id: id, Settings: settings}); err != nil {
		t.Fatal(err)
	}
	listed, err := api.ListIndexers(t.Context(), &pb.ListIndexersRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range listed.GetIndexers() {
		if row.GetId() == id && !row.GetSettings().GetTorznab().GetUseByparr() {
			t.Fatalf("listed settings = %v", row.GetSettings())
		}
	}
	test(id)
	if !reached("feed with the switch") {
		t.Fatal("feed with the switch did not reach Byparr")
	}
	categories(true)
	if !reached("categories with the switch") {
		t.Fatal("categories with the switch did not reach Byparr")
	}
}
