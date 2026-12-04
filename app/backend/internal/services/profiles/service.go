// Package profiles serves synced quality profiles and their TRaSH selection.
package profiles

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/profiles"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/internal/issuewire"
)

// Service serves the ProfileService and ProfileSyncService RPCs.
type Service struct {
	store *core.Store
	job   *tasks.Handle
}

// New builds the service for the profiles store and its sync job.
func New(store *core.Store, job *tasks.Handle) *Service {
	return &Service{store: store, job: job}
}

// Register mounts both profile services.
func (s *Service) Register(server *connect.Server) {
	armadarrv1connect.RegisterProfileServiceHandler(server, s)
	armadarrv1connect.RegisterProfileSyncServiceHandler(server, s)
}

// ListQualityProfiles lists synced profiles with their usage counts.
func (s *Service) ListQualityProfiles(ctx context.Context, req *pb.ListQualityProfilesRequest) (*pb.ListQualityProfilesResponse, error) {
	var kind parser.MediaKind
	switch req.GetMediaKind() {
	case pb.ProfileMediaKind_PROFILE_MEDIA_KIND_MOVIE:
		kind = parser.MediaMovie
	case pb.ProfileMediaKind_PROFILE_MEDIA_KIND_SERIES:
		kind = parser.MediaSeries
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, "media_kind must be movie or series")
	}
	summaries, err := s.store.ListQualityProfiles(ctx, kind)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not list quality profiles")
	}
	result := &pb.ListQualityProfilesResponse{Profiles: make([]*pb.QualityProfileSummary, 0, len(summaries))}
	for _, summary := range summaries {
		result.Profiles = append(result.Profiles, encodeSummary(summary))
	}
	return result, nil
}

// GetQualityProfile returns a synced profile's quality ladder and scores.
func (s *Service) GetQualityProfile(ctx context.Context, req *pb.GetQualityProfileRequest) (*pb.GetQualityProfileResponse, error) {
	id, err := uuid.Parse(req.GetId())
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, "quality profile not found")
	}
	profile, err := s.store.GetQualityProfile(ctx, id)
	if errors.Is(err, core.ErrProfileNotFound) {
		return nil, connect.NewError(connect.CodeNotFound, "quality profile not found")
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not read quality profile")
	}
	return &pb.GetQualityProfileResponse{Profile: encodeProfile(profile)}, nil
}

// GetGuide returns the stored index from a completed guide download.
func (s *Service) GetGuide(ctx context.Context, _ *pb.GetGuideRequest) (*pb.GetGuideResponse, error) {
	guide, err := s.store.GetGuide(ctx)
	if errors.Is(err, core.ErrGuideUnavailable) {
		return nil, connect.NewError(connect.CodeUnavailable, "TRaSH guide is not available yet")
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not read TRaSH guide index")
	}
	return &pb.GetGuideResponse{Movie: encodeGuide(guide.Movie), Series: encodeGuide(guide.Series), GuideCommit: guide.Commit}, nil
}

// GetSyncSettings returns the selection to apply on the next sync.
func (s *Service) GetSyncSettings(ctx context.Context, _ *pb.GetSyncSettingsRequest) (*pb.GetSyncSettingsResponse, error) {
	selection, err := s.store.GetSyncSettings(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not read profile sync settings")
	}
	return &pb.GetSyncSettingsResponse{Settings: &pb.ProfileSyncSettings{
		Movie: encodeSelection(selection.Movie), Series: encodeSelection(selection.Series),
	}}, nil
}

// UpdateSyncSettings validates and stores a selection, then requests a sync.
func (s *Service) UpdateSyncSettings(ctx context.Context, req *pb.UpdateSyncSettingsRequest) (*pb.UpdateSyncSettingsResponse, error) {
	settings := req.GetSettings()
	err := s.store.UpdateSyncSettings(ctx, core.Selection{
		Movie: decodeSelection(settings.GetMovie()), Series: decodeSelection(settings.GetSeries()),
	})
	var invalid *core.InvalidSelection
	var used *core.ProfileInUse
	switch {
	case errors.Is(err, core.ErrGuideUnavailable):
		return nil, connect.NewError(connect.CodeUnavailable, "TRaSH guide is not available yet")
	case errors.As(err, &invalid):
		return nil, connect.NewError(connect.CodeInvalidArgument, invalid.Error())
	case errors.As(err, &used):
		return nil, connect.NewError(connect.CodeFailedPrecondition, used.Error())
	case err != nil:
		return nil, connect.NewError(connect.CodeInternal, "could not save profile sync settings")
	}
	s.job.Request()
	return &pb.UpdateSyncSettingsResponse{}, nil
}

// SyncNow requests a run of the sync job.
func (s *Service) SyncNow(_ context.Context, _ *pb.SyncNowRequest) (*pb.SyncNowResponse, error) {
	s.job.Request()
	return &pb.SyncNowResponse{}, nil
}

// GetSyncStatus returns the job schedule and its most recent downloaded commit.
func (s *Service) GetSyncStatus(ctx context.Context, _ *pb.GetSyncStatusRequest) (*pb.GetSyncStatusResponse, error) {
	status, err := s.job.Status(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not read profile sync status")
	}
	guide, err := s.store.GetGuide(ctx)
	if err != nil && !errors.Is(err, core.ErrGuideUnavailable) {
		return nil, connect.NewError(connect.CodeInternal, "could not read TRaSH guide commit")
	}
	state := pb.TaskState_TASK_STATE_IDLE
	switch status.State {
	case tasks.Pending:
		state = pb.TaskState_TASK_STATE_PENDING
	case tasks.Running:
		state = pb.TaskState_TASK_STATE_RUNNING
	}
	return &pb.GetSyncStatusResponse{Task: &pb.Task{
		Name: string(status.Name), State: state, Queued: status.Queued,
		StartedAt: timestamp(status.StartedAt), FinishedAt: timestamp(status.FinishedAt), NextAt: timestamp(status.NextAt),
		Failures: int32(status.Failures), //nolint:gosec // task_runs stores an integer
		Failure:  issuewire.Encode(status.Failure),
	}, GuideCommit: guide.Commit}, nil
}

func timestamp(value time.Time) *timestamppb.Timestamp {
	if value.IsZero() {
		return nil
	}
	return timestamppb.New(value)
}
