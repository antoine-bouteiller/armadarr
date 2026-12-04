package main

import (
	"net/http"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

func TestStartsPrivateTaskAndIssueServices(t *testing.T) {
	app := start(t, dbtest.NewUnmigrated(t))
	waitHealthy(t, app.health, app.done)
	client := connect.NewClient(connecthttp.NewTransport(http.DefaultClient, "http://"+app.listeners[0]+"/api"))

	t.Run("tasks", func(t *testing.T) {
		api := armadarrv1connect.NewTaskServiceClient(client)
		if _, err := api.ListTasks(t.Context(), &pb.ListTasksRequest{}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("issues", func(t *testing.T) {
		api := armadarrv1connect.NewIssueServiceClient(client)
		if _, err := api.ListIssues(t.Context(), &pb.ListIssuesRequest{}); err != nil {
			t.Fatal(err)
		}
	})
}
