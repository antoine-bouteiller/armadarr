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

func TestStartsPrivateServices(t *testing.T) {
	app := start(t, dbtest.NewUnmigrated(t))
	waitHealthy(t, app.health, app.done)
	client := connect.NewClient(connecthttp.NewTransport(http.DefaultClient, "http://"+app.listeners[0]+"/api"))

	t.Run("tasks", func(t *testing.T) {
		api := armadarrv1connect.NewTaskServiceClient(client)
		if _, err := api.ListTasks(t.Context(), &pb.ListTasksRequest{}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("plex", func(t *testing.T) {
		ctx := t.Context()
		link, err := armadarrv1connect.NewPlexServiceClient(client).GetPlex(ctx, &pb.GetPlexRequest{})
		if err != nil || link.GetLink().GetAccountLinked() {
			t.Fatalf("fresh account = %v, %v", link, err)
		}
		for _, name := range []string{"plex.sync", "plex.verify"} {
			if _, err := armadarrv1connect.NewTaskServiceClient(client).RunTask(ctx, &pb.RunTaskRequest{Name: name}); err != nil {
				t.Error(err)
			}
		}
	})
	t.Run("subtitles", func(t *testing.T) {
		ctx := t.Context()
		if _, err := armadarrv1connect.NewSubtitlesServiceClient(client).ListMissingSubtitles(ctx, &pb.ListMissingSubtitlesRequest{}); err != nil {
			t.Error(err)
		}
		if _, err := armadarrv1connect.NewSubtitleProvidersServiceClient(client).ListSubtitleProviders(ctx, &pb.ListSubtitleProvidersRequest{}); err != nil {
			t.Error(err)
		}
		if _, err := armadarrv1connect.NewSubtitleTranslationServiceClient(client).ListTranslationProviders(ctx, &pb.ListTranslationProvidersRequest{}); err != nil {
			t.Error(err)
		}
		if _, err := armadarrv1connect.NewTaskServiceClient(client).RunTask(ctx, &pb.RunTaskRequest{Name: "subtitles.search"}); err != nil {
			t.Error(err)
		}
	})
	t.Run("grabbing", func(t *testing.T) {
		api := armadarrv1connect.NewGrabbingServiceClient(client)
		stream, err := api.Search(t.Context(), &pb.SearchRequest{})
		if err == nil {
			defer func() { _ = stream.Close() }()
			_, err = stream.Receive()
		}
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("Search without a target: got %v, want InvalidArgument", err)
		}
	})
	t.Run("download activity", func(t *testing.T) {
		api := armadarrv1connect.NewDownloadActivityServiceClient(client)
		if _, err := api.ResolveRemoval(t.Context(), &pb.ResolveRemovalRequest{}); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("ResolveRemoval without an issue: got %v, want InvalidArgument", err)
		}
	})
	t.Run("issues", func(t *testing.T) {
		api := armadarrv1connect.NewIssueServiceClient(client)
		if _, err := api.ListIssues(t.Context(), &pb.ListIssuesRequest{}); err != nil {
			t.Fatal(err)
		}
	})
}
