package downloads_test

import (
	"testing"

	"connectrpc.com/connect/v2"

	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/downloads"
)

func TestImportDecisionsRequireAnIssueAndAssignmentTarget(t *testing.T) {
	service := downloads.New(nil, nil, nil)
	movie := &pb.AssignImportFileRequest_Movie{Movie: true}
	for _, req := range []*pb.AssignImportFileRequest{
		{ClientId: 7, ItemId: "item", File: "video.mkv", Target: movie},
		{ClientId: 7, ItemId: "item", File: "video.mkv", IssueId: 81},
	} {
		if _, err := service.AssignImportFile(t.Context(), req); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("assignment %v: %v", req, err)
		}
	}
	if _, err := service.RetryImport(t.Context(), &pb.RetryImportRequest{ClientId: 7, ItemId: "item"}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("retry without issue: %v", err)
	}
}
