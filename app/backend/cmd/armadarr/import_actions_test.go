package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	rpc "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

func TestImportAssignUnmatchedMovie(t *testing.T) {
	server := newImportServer(t, "movie")
	movie, dir := server.movie(t, "Sundial", 123, "en")
	const name = "a1b2c3.mkv"
	importFFmpeg(t, filepath.Join(server.downloads, name), "-c:v", "libx264", "-c:a", "aac", "-metadata:s:a", "language=eng")
	server.torrent(t, testHash, "Sundial.2020.1080p.BluRay-GRP", "movies", "uploading", name)
	server.enable(t)
	server.wait(t, "linked movie", func() bool { return server.item(t, testHash).GetLink().GetCoverage().GetMovieId() == movie })
	var issue *pb.Issue
	server.wait(t, "unmatched file issue", func() bool { issue = server.issue(t, testHash, name, "unmatched_file"); return issue != nil })
	if got := server.issues(t); len(got) != 1 || server.item(t, testHash).GetLink().GetImported() || server.movieFile(t, movie) != nil {
		t.Fatalf("unassigned movie imported or unexpected issues: %v", got)
	}
	server.history(t)
	api := rpc.NewDownloadActivityServiceClient(server.client)
	request := &pb.AssignImportFileRequest{ClientId: server.clientID, ItemId: testHash, IssueId: issue.GetId(), File: name, Target: &pb.AssignImportFileRequest_Movie{Movie: true}}
	for _, tc := range []struct {
		name   string
		change func(*pb.AssignImportFileRequest)
	}{
		{"episode on movie link", func(in *pb.AssignImportFileRequest) { in.Target = &pb.AssignImportFileRequest_EpisodeId{EpisodeId: 1} }},
		{"unlisted file", func(in *pb.AssignImportFileRequest) { in.File = "missing.mkv" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := proto.CloneOf(request)
			tc.change(in)
			_, err := api.AssignImportFile(t.Context(), in)
			wantImportPrecondition(t, err)
		})
	}
	// Keep the issue/dialog unchanged, but remove its file from the live manifest.
	writeImportFile(t, filepath.Join(server.downloads, "notes.txt"), "fixture")
	server.torrent(t, testHash, "Sundial.2020.1080p.BluRay-GRP", "movies", "uploading", "notes.txt")
	_, gone := api.AssignImportFile(t.Context(), request)
	wantImportPrecondition(t, gone)
	server.torrent(t, testHash, "Sundial.2020.1080p.BluRay-GRP", "movies", "uploading", name)
	_, err := api.RetryImport(t.Context(), &pb.RetryImportRequest{ClientId: server.clientID, ItemId: testHash, IssueId: issue.GetId()})
	wantImportPrecondition(t, err)
	if _, err := api.AssignImportFile(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	server.wait(t, "assigned movie imported and issue cleared", func() bool { return server.item(t, testHash).GetLink().GetImported() && len(server.issues(t)) == 0 })
	path := server.movieFile(t, movie).GetPath()
	if got := importInventory(t, dir); !slices.Equal(got, []string{path}) || filepath.Ext(path) != ".mp4" {
		t.Fatalf("assigned movie path=%q; title files=%v", path, got)
	}
	_, err = api.AssignImportFile(t.Context(), request)
	wantImportPrecondition(t, err)
	server.history(t, fmt.Sprintf("%s/M%d", testHash, movie))
	server.restartCompleted(t)
	if !server.item(t, testHash).GetLink().GetImported() || len(server.issues(t)) != 0 || server.movieFile(t, movie).GetPath() != path {
		t.Fatal("assignment did not survive restart")
	}
	server.history(t, fmt.Sprintf("%s/M%d", testHash, movie))
}

func wantImportPrecondition(t *testing.T, err error) {
	t.Helper()
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("got %v, want FailedPrecondition", err)
	}
}
