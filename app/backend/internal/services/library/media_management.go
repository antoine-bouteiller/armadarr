package library

import (
	"context"

	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
)

// GetMediaManagement returns the import mode setting.
func (s *Service) GetMediaManagement(ctx context.Context, _ *pb.GetMediaManagementRequest) (*pb.GetMediaManagementResponse, error) {
	value, err := s.catalog.MediaManagement(ctx)
	if err != nil {
		return nil, rpcError(err, "could not read media management")
	}
	return &pb.GetMediaManagementResponse{MediaManagement: &pb.MediaManagement{ImportMode: value.ImportMode}}, nil
}

// UpdateMediaManagement stores the import mode setting.
func (s *Service) UpdateMediaManagement(ctx context.Context, req *pb.UpdateMediaManagementRequest) (*pb.UpdateMediaManagementResponse, error) {
	value := core.MediaManagement{ImportMode: req.GetMediaManagement().GetImportMode()}
	if err := s.catalog.UpdateMediaManagement(ctx, value); err != nil {
		return nil, rpcError(err, "could not save media management")
	}
	return &pb.UpdateMediaManagementResponse{}, nil
}
