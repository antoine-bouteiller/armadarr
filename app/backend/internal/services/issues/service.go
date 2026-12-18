// Package issues serves the current problems reported by background work.
package issues

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/titlelabel"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/internal/issuewire"
)

// Service handles the issue RPCs.
type Service struct {
	store  *tasks.Store
	titles titlelabel.Resolver
}

// New builds the service for an issue store.
func New(store *tasks.Store, titles titlelabel.Resolver) *Service {
	return &Service{store: store, titles: titles}
}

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
	ids := make([]int32, len(listed))
	for i, issue := range listed {
		ids[i] = issue.ID
	}
	titles, err := s.titles.Issues(ctx, ids)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not list issues")
	}
	result := &pb.ListIssuesResponse{Issues: make([]*pb.Issue, 0, len(listed))}
	for _, issue := range listed {
		encoded := issuewire.Encode(&issue)
		encoded.Title = titles[issue.ID]
		result.Issues = append(result.Issues, encoded)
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

func changeIssue(ctx context.Context, id int32, change func(context.Context, int32) error) error {
	if err := change(ctx, id); err != nil {
		if errors.Is(err, tasks.ErrIssueNotFound) {
			return rpcerror.New(connect.CodeNotFound, "issue_not_found", tasks.ErrIssueNotFound.Error(), nil)
		}
		return connect.NewError(connect.CodeInternal, "could not update issue")
	}
	return nil
}
