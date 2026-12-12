package downloads

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients/qbittorrent"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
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
	client, password, err := s.decodeClient(ctx, req.GetClient(), false)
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
		return nil, clientMutationError(err, req.GetClient().GetName())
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
	s.mutations.Lock()
	defer s.mutations.Unlock()
	client, password, err := s.decodeClient(ctx, req.GetClient(), true)
	if err != nil {
		return nil, err
	}
	client.ID = req.GetClient().GetId()
	client, err = s.store.Update(ctx, client, password)
	if err != nil {
		return nil, clientMutationError(err, req.GetClient().GetName())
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
	id := req.GetClientId()

	s.mutations.Lock()
	defer s.mutations.Unlock()
	if err := s.queue.DeleteClient(ctx, id); err != nil {
		return nil, rpcError(err)
	}
	return &pb.DeleteClientResponse{}, nil
}

// SetDefaultClient changes the grab destination without restarting either client's poller.
func (s *Service) SetDefaultClient(ctx context.Context, req *pb.SetDefaultClientRequest) (*pb.SetDefaultClientResponse, error) {
	if err := s.store.SetDefault(ctx, req.GetClientId()); err != nil {
		if errors.Is(err, downloadclients.ErrClientDisabled) {
			return nil, rpcerror.New(connect.CodeFailedPrecondition, "download_default_client_disabled", "enable the download client before making it the default", nil)
		}
		return nil, rpcError(err)
	}
	return &pb.SetDefaultClientResponse{}, nil
}

func (s *Service) decodeClient(ctx context.Context, req *pb.DownloadClient, updating bool) (downloadclients.Client, *json.RawMessage, error) {
	if strings.TrimSpace(req.GetName()) == "" {
		return downloadclients.Client{}, nil, rpcerror.New(connect.CodeInvalidArgument, "download_client_name_required", "download client name is required", nil)
	}
	settings := req.GetQbittorrent()
	driver, ok := s.drivers[downloadclients.KindQbittorrent]
	if settings == nil || !ok {
		return downloadclients.Client{}, nil, rpcerror.New(connect.CodeInvalidArgument, "download_client_settings_required", "unsupported or missing download client settings", nil)
	}
	config := qbittorrent.Settings{MovieCategory: qbittorrent.DefaultMovieCategory, SeriesCategory: qbittorrent.DefaultSeriesCategory}
	if updating && (settings.MovieCategory == nil || settings.SeriesCategory == nil) {
		// Older callers don't send categories. Preserve their stored values while holding the mutation lock.
		stored, err := s.store.Get(ctx, req.GetId())
		if err != nil {
			return downloadclients.Client{}, nil, rpcError(err)
		}
		if err := json.Unmarshal(stored.Settings, &config); err != nil {
			return downloadclients.Client{}, nil, connect.NewError(connect.CodeInternal, "invalid stored download client settings")
		}
	}
	config.URL, config.Username = settings.GetUrl(), settings.GetUsername()
	if settings.MovieCategory != nil {
		config.MovieCategory = strings.TrimSpace(settings.GetMovieCategory())
	}
	if settings.SeriesCategory != nil {
		config.SeriesCategory = strings.TrimSpace(settings.GetSeriesCategory())
	}
	public, err := json.Marshal(config)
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
		return downloadclients.Client{}, nil, rpcerror.New(connect.CodeInvalidArgument, "download_client_settings_invalid", err.Error(), nil)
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
		Id: client.ID, Name: client.Name, Enabled: client.Enabled, IsDefault: client.IsDefault,
		Settings: &pb.DownloadClient_Qbittorrent{Qbittorrent: &pb.QbittorrentSettings{
			Url: settings.URL, Username: settings.Username, HasPassword: client.HasPassword,
			MovieCategory: &settings.MovieCategory, SeriesCategory: &settings.SeriesCategory,
		}},
	}, nil
}
