package main

import (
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
