package downloads

import (
	"context"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

// GetQueue returns the latest view of the enabled clients.
func (s *Service) GetQueue(context.Context, *pb.GetQueueRequest) (*pb.GetQueueResponse, error) {
	return &pb.GetQueueResponse{Queues: encodeQueues(s.queue.Snapshot())}, nil
}

// WatchQueue sends a snapshot followed by changes until the subscription ends.
func (s *Service) WatchQueue(ctx context.Context, _ *pb.WatchQueueRequest, stream armadarrv1connect.DownloadQueueServiceWatchQueueServerStream) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	snapshot, events := s.queue.Subscribe(ctx)
	if err := stream.Send(&pb.WatchQueueResponse{Event: &pb.WatchQueueResponse_Snapshot{
		Snapshot: &pb.QueueSnapshot{Queues: encodeQueues(snapshot.Queues), SpeedHistory: snapshot.SpeedHistory},
	}}); err != nil {
		return err
	}
	for event := range events {
		msg := &pb.WatchQueueResponse{}
		switch event := event.(type) {
		case downloadclients.ItemsChanged:
			msg.Event = &pb.WatchQueueResponse_ItemsChanged{ItemsChanged: &pb.ItemsChanged{
				ClientId: event.ClientID, Upserted: encodeItems(event.Upserted), Removed: event.Removed,
			}}
		case downloadclients.ClientStateChanged:
			msg.Event = &pb.WatchQueueResponse_ClientStateChanged{ClientStateChanged: &pb.ClientStateChanged{
				ClientId: event.ClientID, State: encodeState(event.State),
			}}
		case downloadclients.ClientRemoved:
			msg.Event = &pb.WatchQueueResponse_ClientRemoved{ClientRemoved: &pb.ClientRemoved{ClientId: event.ClientID}}
		case downloadclients.SpeedSampled:
			msg.Event = &pb.WatchQueueResponse_SpeedSampled{SpeedSampled: &pb.SpeedSampled{BytesPerSecond: event.BytesPerSecond}}
		case downloadclients.Resync:
			msg.Event = &pb.WatchQueueResponse_Resync{Resync: &pb.Resync{}}
			return stream.Send(msg)
		default:
			return connect.NewError(connect.CodeInternal, "unknown download queue event")
		}
		if err := stream.Send(msg); err != nil {
			return err
		}
	}
	return nil
}

func encodeQueues(queues []downloadclients.ClientQueue) []*pb.ClientQueue {
	result := make([]*pb.ClientQueue, 0, len(queues))
	for _, queue := range queues {
		result = append(result, &pb.ClientQueue{
			ClientId: queue.ClientID, State: encodeState(queue.State), Items: encodeItems(queue.Items),
		})
	}
	return result
}

func encodeState(state downloadclients.ClientState) *pb.ClientState {
	var status pb.ConnectionStatus
	switch state.Status {
	case downloadclients.Connecting:
		status = pb.ConnectionStatus_CONNECTION_STATUS_CONNECTING
	case downloadclients.Connected:
		status = pb.ConnectionStatus_CONNECTION_STATUS_CONNECTED
	case downloadclients.ConnectionUnreachable:
		status = pb.ConnectionStatus_CONNECTION_STATUS_UNREACHABLE
	}
	var sessionID string
	if state.SessionID != uuid.Nil {
		sessionID = state.SessionID.String()
	}
	return &pb.ClientState{Status: status, Error: state.Error, SessionId: sessionID}
}

func encodeItems(items []downloadclients.Item) []*pb.DownloadItem {
	result := make([]*pb.DownloadItem, 0, len(items))
	for _, item := range items {
		var addedAt *timestamppb.Timestamp
		if !item.AddedAt.IsZero() {
			addedAt = timestamppb.New(item.AddedAt)
		}
		result = append(result, &pb.DownloadItem{
			Id: item.ID, Name: item.Name, Category: item.Category, Status: encodeStatus(item.Status),
			Message: item.Message, Progress: item.Progress, SizeBytes: item.SizeBytes,
			RemainingBytes: item.RemainingBytes, DownloadSpeed: item.DownloadSpeed, UploadSpeed: item.UploadSpeed,
			Seeders: item.Seeders, ConnectedSeeders: item.ConnectedSeeders,
			Leechers: item.Leechers, ConnectedLeechers: item.ConnectedLeechers,
			Eta: durationpb.New(item.ETA), ContentPath: item.ContentPath, AddedAt: addedAt,
			Link: encodeLink(item.Link),
		})
	}
	return result
}

func encodeLink(link *activity.Link) *pb.DownloadLink {
	if link == nil {
		return nil
	}
	wire := &pb.DownloadLink{Coverage: &pb.DownloadCoverage{}, Imported: link.Imported}
	if link.MovieID != 0 {
		wire.Coverage.Media = &pb.DownloadCoverage_MovieId{MovieId: link.MovieID}
	} else {
		wire.Coverage.Media = &pb.DownloadCoverage_Series{Series: &pb.DownloadEpisodeCoverage{
			SeriesId: link.SeriesID, EpisodeIds: link.EffectiveEpisodeIDs,
		}}
	}
	switch link.Origin {
	case "grabbed":
		wire.Origin = pb.DownloadLinkOrigin_DOWNLOAD_LINK_ORIGIN_GRABBED
	case "operator":
		wire.Origin = pb.DownloadLinkOrigin_DOWNLOAD_LINK_ORIGIN_OPERATOR
	case "automatic":
		wire.Origin = pb.DownloadLinkOrigin_DOWNLOAD_LINK_ORIGIN_AUTOMATIC
	}
	return wire
}

func encodeStatus(status downloadclients.Status) pb.DownloadStatus {
	switch status {
	case downloadclients.Queued:
		return pb.DownloadStatus_DOWNLOAD_STATUS_QUEUED
	case downloadclients.Downloading:
		return pb.DownloadStatus_DOWNLOAD_STATUS_DOWNLOADING
	case downloadclients.Stalled:
		return pb.DownloadStatus_DOWNLOAD_STATUS_STALLED
	case downloadclients.Paused:
		return pb.DownloadStatus_DOWNLOAD_STATUS_PAUSED
	case downloadclients.Checking:
		return pb.DownloadStatus_DOWNLOAD_STATUS_CHECKING
	case downloadclients.Completed:
		return pb.DownloadStatus_DOWNLOAD_STATUS_COMPLETED
	case downloadclients.Failed:
		return pb.DownloadStatus_DOWNLOAD_STATUS_FAILED
	default:
		return pb.DownloadStatus_DOWNLOAD_STATUS_UNKNOWN
	}
}
