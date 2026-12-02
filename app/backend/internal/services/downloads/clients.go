package downloads

import (
	"context"
	"encoding/json"
	"strings"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients/qbittorrent"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
)

// ListClients lists the configured clients without opening their credentials.
func (s *Service) ListClients(ctx context.Context, _ *pb.ListClientsRequest) (*pb.ListClientsResponse, error) {
	clients, err := s.store.List(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	response := &pb.ListClientsResponse{Clients: make([]*pb.DownloadClient, 0, len(clients))}
	for _, client := range clients {
		encoded, err := encodeClient(client)
		if err != nil {
			return nil, err
		}
		response.Clients = append(response.Clients, encoded)
	}
	return response, nil
}

// CreateClient validates and saves a new client and starts polling if enabled.
func (s *Service) CreateClient(ctx context.Context, req *pb.CreateClientRequest) (*pb.CreateClientResponse, error) {
	client, password, err := s.decodeClient(req.GetClient())
	if err != nil {
		return nil, err
	}
	var credentials json.RawMessage
	if password != nil {
		credentials = *password
	}

	s.mutations.Lock()
	defer s.mutations.Unlock()
	client, err = s.store.Create(ctx, client, credentials)
	if err != nil {
		return nil, rpcError(err)
	}
	s.queue.Start(client)
	encoded, err := encodeClient(client)
	if err != nil {
		return nil, err
	}
	return &pb.CreateClientResponse{Client: encoded}, nil
}

// UpdateClient saves validated settings, retaining credentials when the password is omitted.
func (s *Service) UpdateClient(ctx context.Context, req *pb.UpdateClientRequest) (*pb.UpdateClientResponse, error) {
	id, err := parseClientID(req.GetClient().GetId())
	if err != nil {
		return nil, err
	}
	client, password, err := s.decodeClient(req.GetClient())
	if err != nil {
		return nil, err
	}
	client.ID = id

	s.mutations.Lock()
	defer s.mutations.Unlock()
	client, err = s.store.Update(ctx, client, password)
	if err != nil {
		return nil, rpcError(err)
	}
	s.queue.Start(client)
	encoded, err := encodeClient(client)
	if err != nil {
		return nil, err
	}
	return &pb.UpdateClientResponse{Client: encoded}, nil
}

// DeleteClient removes the configuration and stops its poller.
func (s *Service) DeleteClient(ctx context.Context, req *pb.DeleteClientRequest) (*pb.DeleteClientResponse, error) {
	id, err := parseClientID(req.GetClientId())
	if err != nil {
		return nil, err
	}

	s.mutations.Lock()
	defer s.mutations.Unlock()
	if err := s.store.Delete(ctx, id); err != nil {
		return nil, rpcError(err)
	}
	s.queue.Stop(id)
	return &pb.DeleteClientResponse{}, nil
}

func (s *Service) decodeClient(req *pb.DownloadClient) (downloadclients.Client, *json.RawMessage, error) {
	if strings.TrimSpace(req.GetName()) == "" {
		return downloadclients.Client{}, nil, connect.NewError(connect.CodeInvalidArgument, "download client name is required")
	}
	settings := req.GetQbittorrent()
	driver, ok := s.drivers[downloadclients.KindQbittorrent]
	if settings == nil || !ok {
		return downloadclients.Client{}, nil, connect.NewError(connect.CodeInvalidArgument, "unsupported or missing download client settings")
	}
	public, err := json.Marshal(qbittorrent.Settings{URL: settings.GetUrl(), Username: settings.GetUsername()})
	if err != nil {
		return downloadclients.Client{}, nil, rpcError(err)
	}
	var credentials json.RawMessage
	if password := settings.GetPassword(); password != "" {
		credentials, err = json.Marshal(qbittorrent.Secrets{Password: password}) //nolint:gosec // the store seals this payload before persisting it
		if err != nil {
			return downloadclients.Client{}, nil, rpcError(err)
		}
	}
	// Validate the supplied fields; the queue opens retained credentials only after commit.
	if _, err := driver.Open(public, credentials); err != nil {
		return downloadclients.Client{}, nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	var password *json.RawMessage
	if settings.Password != nil {
		// A present but empty password clears credentials instead of retaining them.
		password = &credentials
	}
	return downloadclients.Client{
		Name: req.GetName(), Kind: downloadclients.KindQbittorrent, Enabled: req.GetEnabled(), Settings: public,
	}, password, nil
}

func encodeClient(client downloadclients.Client) (*pb.DownloadClient, error) {
	if client.Kind != downloadclients.KindQbittorrent {
		return nil, connect.NewError(connect.CodeInternal, "unsupported stored download client kind")
	}
	var settings qbittorrent.Settings
	if err := json.Unmarshal(client.Settings, &settings); err != nil {
		return nil, connect.NewError(connect.CodeInternal, "invalid stored download client settings")
	}
	return &pb.DownloadClient{
		Id: client.ID.String(), Name: client.Name, Enabled: client.Enabled,
		Settings: &pb.DownloadClient_Qbittorrent{Qbittorrent: &pb.QbittorrentSettings{
			Url: settings.URL, Username: settings.Username, HasPassword: client.HasPassword,
		}},
	}, nil
}
