// Package tasks serves the schedule and manual requests of registered jobs.
package tasks

import (
	"context"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/timestamppb"

	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/internal/issuewire"
)

// Service handles the task RPCs.
type Service struct{ manager *core.Manager }

// New builds the service for a task manager.
func New(manager *core.Manager) *Service { return &Service{manager: manager} }

// Register mounts the task RPCs on server.
func (s *Service) Register(server *connect.Server) {
	armadarrv1connect.RegisterTaskServiceHandler(server, s)
}

// ListTasks lists registered jobs in registration order.
func (s *Service) ListTasks(ctx context.Context, _ *pb.ListTasksRequest) (*pb.ListTasksResponse, error) {
	statuses, err := s.manager.List(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not list tasks")
	}
	result := &pb.ListTasksResponse{Tasks: make([]*pb.Task, 0, len(statuses))}
	for _, status := range statuses {
		result.Tasks = append(result.Tasks, &pb.Task{
			Name: string(status.Name), State: encodeState(status.State), Queued: status.Queued,
			StartedAt: timestamp(status.StartedAt), FinishedAt: timestamp(status.FinishedAt),
			Failures: int32(status.Failures), //nolint:gosec // the store persists the count as an integer
			Failure:  issuewire.Encode(status.Failure), NextAt: timestamp(status.NextAt),
		})
	}
	return result, nil
}

// RunTask requests the registered job with the given name.
func (s *Service) RunTask(_ context.Context, req *pb.RunTaskRequest) (*pb.RunTaskResponse, error) {
	if !s.manager.Request(core.TaskName(req.GetName())) {
		return nil, rpcerror.New(connect.CodeNotFound, "task_not_found", "task not found", map[string]string{"name": req.GetName()})
	}
	return &pb.RunTaskResponse{}, nil
}

func encodeState(state core.State) pb.TaskState {
	switch state {
	case core.Idle:
		return pb.TaskState_TASK_STATE_IDLE
	case core.Pending:
		return pb.TaskState_TASK_STATE_PENDING
	case core.Running:
		return pb.TaskState_TASK_STATE_RUNNING
	default:
		return pb.TaskState_TASK_STATE_UNSPECIFIED
	}
}

func timestamp(value time.Time) *timestamppb.Timestamp {
	if value.IsZero() {
		return nil
	}
	return timestamppb.New(value)
}
