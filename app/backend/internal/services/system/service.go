// Package system serves host metrics over Connect.
package system

import (
	"context"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/system"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

// Service streams host measurements to private clients.
type Service struct {
	monitor *system.Monitor
}

// New binds system streams to the host monitor.
func New(monitor *system.Monitor) *Service {
	return &Service{monitor: monitor}
}

// Register mounts the system RPCs.
func (s *Service) Register(server *connect.Server) {
	armadarrv1connect.RegisterSystemServiceHandler(server, s)
}

// WatchSystemStatus sends one status per sampling interval until the subscriber leaves.
func (s *Service) WatchSystemStatus(ctx context.Context, _ *pb.WatchSystemStatusRequest, stream armadarrv1connect.SystemServiceWatchSystemStatusServerStream) error {
	prev := s.monitor.ReadCPU()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			var status system.Status
			status, prev = s.monitor.Sample(ctx, prev)
			if ctx.Err() != nil {
				return nil
			}
			if err := stream.Send(&pb.WatchSystemStatusResponse{Status: encodeStatus(status)}); err != nil {
				return err
			}
		}
	}
}

func encodeStatus(status system.Status) *pb.SystemStatus {
	result := &pb.SystemStatus{
		CpuUsage: status.CPUUsage, CpuCores: status.CPUCores,
		MemoryUsedBytes: status.MemoryUsedBytes, MemoryTotalBytes: status.MemoryTotalBytes,
	}
	for _, fs := range status.Filesystems {
		result.Filesystems = append(result.Filesystems, &pb.Filesystem{
			MountPoint: fs.MountPoint, FsType: fs.FSType, Unavailable: fs.Unavailable,
			SizeBytes: fs.SizeBytes, UsedBytes: fs.UsedBytes, AvailableBytes: fs.AvailableBytes,
		})
	}
	return result
}
