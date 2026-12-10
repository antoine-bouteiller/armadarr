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
		return nil, connect.NewError(connect.CodeInvalidArgument, "invalid download client session ID")
	}
	if !req.GetDeleteFiles() {
		return nil, connect.NewError(connect.CodeInvalidArgument, "confirm permanent deletion of the downloaded files")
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
		return nil, connect.NewError(connect.CodeInvalidArgument, "a download client, item and issue ID are required")
	}
	coverage := req.GetCoverage()
	media := activity.Media{MovieID: coverage.GetMovieId(), SeriesID: coverage.GetSeries().GetSeriesId(), EpisodeIDs: coverage.GetSeries().GetEpisodeIds()}
	if media.MovieID <= 0 && (media.SeriesID <= 0 || len(media.EpisodeIDs) == 0) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "choose a library movie or exact series episodes")
	}
	if err := s.queue.ConfirmCoverage(ctx, req.GetClientId(), req.GetItemId(), req.GetIssueId(), media); err != nil {
		return nil, activityError(err)
	}
	return &pb.ConfirmCoverageResponse{}, nil
}

// ResolveRemoval releases pending coverage with the operator's explicit blocklist choice.
func (s *Service) ResolveRemoval(ctx context.Context, req *pb.ResolveRemovalRequest) (*pb.ResolveRemovalResponse, error) {
	if req.GetClientId() <= 0 || req.GetItemId() == "" || req.GetIssueId() <= 0 || req.Blocklist == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "a download client, item, issue ID and blocklist choice are required")
	}
	if err := s.queue.ResolveRemoval(ctx, req.GetClientId(), req.GetItemId(), req.GetIssueId(), req.GetBlocklist()); err != nil {
		return nil, activityError(err)
	}
	return &pb.ResolveRemovalResponse{}, nil
}

func activityError(err error) error {
	switch {
	case errors.Is(err, activity.ErrInvalidMedia):
		return connect.NewError(connect.CodeInvalidArgument, "choose a library movie or exact series episodes")
	case errors.Is(err, activity.ErrConflict):
		return connect.NewError(connect.CodeFailedPrecondition, "download attribution changed; refresh the issue list")
	default:
		return rpcError(err)
	}
}
