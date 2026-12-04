// Package issues serves the current problems reported by background work.
package issues

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/internal/issuewire"
)

// Service handles the issue RPCs.
type Service struct{ store *tasks.Store }

// New builds the service for an issue store.
func New(store *tasks.Store) *Service { return &Service{store: store} }

// Register mounts the issue RPCs on server.
func (s *Service) Register(server *connect.Server) {
	armadarrv1connect.RegisterIssueServiceHandler(server, s)
}

// ListIssues lists current issues, including dismissed ones when requested.
func (s *Service) ListIssues(ctx context.Context, req *pb.ListIssuesRequest) (*pb.ListIssuesResponse, error) {
	listed, err := s.store.ListIssues(ctx, req.GetIncludeDismissed())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not list issues")
	}
	result := &pb.ListIssuesResponse{Issues: make([]*pb.Issue, 0, len(listed))}
	for _, issue := range listed {
		result.Issues = append(result.Issues, issuewire.Encode(&issue))
	}
	return result, nil
}

// DismissIssue hides a current issue from the default list and notification.
func (s *Service) DismissIssue(ctx context.Context, req *pb.DismissIssueRequest) (*pb.DismissIssueResponse, error) {
	if err := changeIssue(ctx, req.GetId(), s.store.DismissIssue); err != nil {
		return nil, err
	}
	return &pb.DismissIssueResponse{}, nil
}

// RestoreIssue undoes dismissal of a current issue.
func (s *Service) RestoreIssue(ctx context.Context, req *pb.RestoreIssueRequest) (*pb.RestoreIssueResponse, error) {
	if err := changeIssue(ctx, req.GetId(), s.store.RestoreIssue); err != nil {
		return nil, err
	}
	return &pb.RestoreIssueResponse{}, nil
}

func changeIssue(ctx context.Context, rawID string, change func(context.Context, uuid.UUID) error) error {
	id, err := uuid.Parse(rawID)
	if err != nil {
		return connect.NewError(connect.CodeInvalidArgument, "invalid issue ID")
	}
	if err := change(ctx, id); err != nil {
		if errors.Is(err, tasks.ErrIssueNotFound) {
			return connect.NewError(connect.CodeNotFound, tasks.ErrIssueNotFound.Error())
		}
		return connect.NewError(connect.CodeInternal, "could not update issue")
	}
	return nil
}
