package downloads

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
)

// ListCategories returns the categories from the running client session.
func (s *Service) ListCategories(ctx context.Context, req *pb.ListCategoriesRequest) (*pb.ListCategoriesResponse, error) {
	categories, err := s.queue.Categories(ctx, req.GetClientId())
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.ListCategoriesResponse{Categories: categories}, nil
}

// PauseDownloads pauses the requested items on the running client session.
func (s *Service) PauseDownloads(ctx context.Context, req *pb.PauseDownloadsRequest) (*pb.PauseDownloadsResponse, error) {
	if err := s.queue.Pause(ctx, req.GetClientId(), req.GetItemIds()); err != nil {
		return nil, rpcError(err)
	}
	return &pb.PauseDownloadsResponse{}, nil
}

// ResumeDownloads resumes the requested items on the running client session.
func (s *Service) ResumeDownloads(ctx context.Context, req *pb.ResumeDownloadsRequest) (*pb.ResumeDownloadsResponse, error) {
	if err := s.queue.Resume(ctx, req.GetClientId(), req.GetItemIds()); err != nil {
		return nil, rpcError(err)
	}
	return &pb.ResumeDownloadsResponse{}, nil
}

// DeleteDownloads deletes the requested items and their downloaded files after explicit confirmation.
func (s *Service) DeleteDownloads(ctx context.Context, req *pb.DeleteDownloadsRequest) (*pb.DeleteDownloadsResponse, error) {
	sessionID, err := uuid.Parse(req.GetSessionId())
	if err != nil || sessionID == uuid.Nil {
		return nil, rpcerror.New(connect.CodeInvalidArgument, "download_session_invalid", "invalid download client session ID", nil)
	}
	if !req.GetDeleteFiles() {
		return nil, rpcerror.New(connect.CodeInvalidArgument, "download_delete_confirmation_required", "confirm permanent deletion of the downloaded files", nil)
	}
	if err := s.queue.Delete(ctx, req.GetClientId(), sessionID, req.GetItemIds()); err != nil {
		return nil, rpcError(err)
	}
	return &pb.DeleteDownloadsResponse{}, nil
}

// AddDownload forwards a torrent source and optional category to the running client session.
func (s *Service) AddDownload(ctx context.Context, req *pb.AddDownloadRequest) (*pb.AddDownloadResponse, error) {
	err := s.queue.Add(ctx, req.GetClientId(), downloadclients.Addition{
		Magnet: req.GetMagnetUri(), TorrentFile: req.GetTorrentFile(), Category: req.GetCategory(),
	})
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.AddDownloadResponse{}, nil
}

// RegisterActivity registers the operator actions on the private server.
func (s *Service) RegisterActivity(server *connect.Server) {
	armadarrv1connect.RegisterDownloadActivityServiceHandler(server, s)
}

// ConfirmCoverage records the exact library match chosen by the operator.
func (s *Service) ConfirmCoverage(ctx context.Context, req *pb.ConfirmCoverageRequest) (*pb.ConfirmCoverageResponse, error) {
	if req.GetClientId() <= 0 || req.GetItemId() == "" || req.GetIssueId() <= 0 {
		return nil, rpcerror.New(connect.CodeInvalidArgument, "download_issue_target_required", "a download client, item and issue ID are required", nil)
	}
	coverage := req.GetCoverage()
	media := activity.Media{MovieID: coverage.GetMovieId(), SeriesID: coverage.GetSeries().GetSeriesId(), EpisodeIDs: coverage.GetSeries().GetEpisodeIds()}
	if media.MovieID <= 0 && (media.SeriesID <= 0 || len(media.EpisodeIDs) == 0) {
		return nil, rpcerror.New(connect.CodeInvalidArgument, "download_coverage_required", "choose a library movie or exact series episodes", nil)
	}
	if err := s.queue.ConfirmCoverage(ctx, req.GetClientId(), req.GetItemId(), req.GetIssueId(), media); err != nil {
		return nil, activityError(err)
	}
	return &pb.ConfirmCoverageResponse{}, nil
}

// ResolveRemoval releases pending coverage with the operator's explicit blocklist choice.
func (s *Service) ResolveRemoval(ctx context.Context, req *pb.ResolveRemovalRequest) (*pb.ResolveRemovalResponse, error) {
	if req.GetClientId() <= 0 || req.GetItemId() == "" || req.GetIssueId() <= 0 || req.Blocklist == nil {
		return nil, rpcerror.New(connect.CodeInvalidArgument, "download_blocklist_choice_required", "a download client, item, issue ID and blocklist choice are required", nil)
	}
	if err := s.queue.ResolveRemoval(ctx, req.GetClientId(), req.GetItemId(), req.GetIssueId(), req.GetBlocklist()); err != nil {
		return nil, activityError(err)
	}
	return &pb.ResolveRemovalResponse{}, nil
}

// AssignImportFile records a target in the linked title for the issue's exact file.
func (s *Service) AssignImportFile(ctx context.Context, req *pb.AssignImportFileRequest) (*pb.AssignImportFileResponse, error) {
	if req.GetClientId() <= 0 || req.GetItemId() == "" || req.GetIssueId() <= 0 || req.GetFile() == "" {
		return nil, rpcerror.New(connect.CodeInvalidArgument, "download_issue_file_required", "a download client, item, issue ID and file are required", nil)
	}
	movie, episodeID := req.GetMovie(), req.GetEpisodeId()
	if !movie && episodeID <= 0 {
		return nil, rpcerror.New(connect.CodeInvalidArgument, "download_import_target_required", "choose the linked movie or one episode", nil)
	}
	if s.importActions == nil {
		return nil, rpcerror.New(connect.CodeUnavailable, "download_import_unavailable", "import actions are unavailable", nil)
	}
	if err := s.importActions.AssignImportFile(ctx, req.GetClientId(), req.GetItemId(), req.GetFile(), req.GetIssueId(), movie, episodeID); err != nil {
		return nil, importDecisionError(err)
	}
	return &pb.AssignImportFileResponse{}, nil
}

// RetryImport requests another pass for the failed import issue instance.
func (s *Service) RetryImport(ctx context.Context, req *pb.RetryImportRequest) (*pb.RetryImportResponse, error) {
	if req.GetClientId() <= 0 || req.GetItemId() == "" || req.GetIssueId() <= 0 {
		return nil, rpcerror.New(connect.CodeInvalidArgument, "download_issue_target_required", "a download client, item and issue ID are required", nil)
	}
	if s.importActions == nil {
		return nil, rpcerror.New(connect.CodeUnavailable, "download_import_unavailable", "import actions are unavailable", nil)
	}
	if err := s.importActions.RetryImport(ctx, req.GetClientId(), req.GetItemId(), req.GetIssueId()); err != nil {
		return nil, importDecisionError(err)
	}
	return &pb.RetryImportResponse{}, nil
}

func importDecisionError(err error) error {
	if errors.Is(err, activity.ErrConflict) {
		return rpcerror.New(connect.CodeFailedPrecondition, "download_import_changed", "download import changed; refresh the issue list", nil)
	}
	return rpcError(err)
}

func activityError(err error) error {
	switch {
	case errors.Is(err, activity.ErrInvalidMedia):
		return rpcerror.New(connect.CodeInvalidArgument, "download_coverage_required", "choose a library movie or exact series episodes", nil)
	case errors.Is(err, activity.ErrConflict):
		return rpcerror.New(connect.CodeFailedPrecondition, "download_attribution_changed", "download attribution changed; refresh the issue list", nil)
	default:
		return rpcError(err)
	}
}
