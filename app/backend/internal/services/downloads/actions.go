package downloads

import (
	"context"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
)

// ListCategories returns the categories from the running client session.
func (s *Service) ListCategories(ctx context.Context, req *pb.ListCategoriesRequest) (*pb.ListCategoriesResponse, error) {
	id, err := parseClientID(req.GetClientId())
	if err != nil {
		return nil, err
	}
	categories, err := s.queue.Categories(ctx, id)
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.ListCategoriesResponse{Categories: categories}, nil
}

// PauseDownloads pauses the requested items on the running client session.
func (s *Service) PauseDownloads(ctx context.Context, req *pb.PauseDownloadsRequest) (*pb.PauseDownloadsResponse, error) {
	id, err := parseClientID(req.GetClientId())
	if err != nil {
		return nil, err
	}
	if err := s.queue.Pause(ctx, id, req.GetItemIds()); err != nil {
		return nil, rpcError(err)
	}
	return &pb.PauseDownloadsResponse{}, nil
}

// ResumeDownloads resumes the requested items on the running client session.
func (s *Service) ResumeDownloads(ctx context.Context, req *pb.ResumeDownloadsRequest) (*pb.ResumeDownloadsResponse, error) {
	id, err := parseClientID(req.GetClientId())
	if err != nil {
		return nil, err
	}
	if err := s.queue.Resume(ctx, id, req.GetItemIds()); err != nil {
		return nil, rpcError(err)
	}
	return &pb.ResumeDownloadsResponse{}, nil
}

// DeleteDownloads deletes the requested items and optionally their files.
func (s *Service) DeleteDownloads(ctx context.Context, req *pb.DeleteDownloadsRequest) (*pb.DeleteDownloadsResponse, error) {
	id, err := parseClientID(req.GetClientId())
	if err != nil {
		return nil, err
	}
	sessionID, err := uuid.Parse(req.GetSessionId())
	if err != nil || sessionID == uuid.Nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "invalid download client session ID")
	}
	if err := s.queue.Delete(ctx, id, sessionID, req.GetItemIds(), req.GetDeleteFiles()); err != nil {
		return nil, rpcError(err)
	}
	return &pb.DeleteDownloadsResponse{}, nil
}

// AddDownload forwards a torrent source and optional category to the running client session.
func (s *Service) AddDownload(ctx context.Context, req *pb.AddDownloadRequest) (*pb.AddDownloadResponse, error) {
	id, err := parseClientID(req.GetClientId())
	if err != nil {
		return nil, err
	}
	err = s.queue.Add(ctx, id, downloadclients.Addition{
		Magnet: req.GetMagnetUri(), TorrentFile: req.GetTorrentFile(), Category: req.GetCategory(),
	})
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.AddDownloadResponse{}, nil
}
