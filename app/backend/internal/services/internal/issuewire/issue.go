// Package issuewire maps stored issues to the shared Connect message.
package issuewire

import (
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
)

// Encode maps a stored issue without exposing notification state.
func Encode(issue *tasks.StoredIssue) *pb.Issue {
	if issue == nil {
		return nil
	}
	result := &pb.Issue{
		Id: issue.ID.String(), Source: string(issue.Source), Scope: issue.Scope,
		Subject: issue.Subject, Reason: string(issue.Reason), Message: issue.Message,
		FirstSeenAt: timestamppb.New(issue.FirstSeenAt),
	}
	if issue.DismissedAt != nil {
		result.DismissedAt = timestamppb.New(*issue.DismissedAt)
	}
	return result
}
