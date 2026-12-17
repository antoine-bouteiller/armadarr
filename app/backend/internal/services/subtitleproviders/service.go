// Package subtitleproviders serves private subtitle provider account settings and statistics.
package subtitleproviders

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/providers"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
)

// Service exposes saved subtitle provider accounts without their secrets.
type Service struct{ providers *providers.Providers }

// New builds the subtitle provider account service.
func New(domain *providers.Providers) *Service { return &Service{providers: domain} }

// Register mounts the subtitle provider account service on the private server.
func (s *Service) Register(server *connect.Server) {
	armadarrv1connect.RegisterSubtitleProvidersServiceHandler(server, s)
}

// ListSubtitleProviders lists saved accounts and their rolling logical-call totals.
func (s *Service) ListSubtitleProviders(ctx context.Context, _ *pb.ListSubtitleProvidersRequest) (*pb.ListSubtitleProvidersResponse, error) {
	accounts, err := s.providers.List(ctx)
	if err != nil {
		return nil, providerError(err, "could not list subtitle providers")
	}
	stats, err := s.providers.Stats(ctx)
	if err != nil {
		return nil, providerError(err, "could not read subtitle provider statistics")
	}
	byID := make(map[int32][]providers.WindowStats, len(stats))
	for _, accountStats := range stats {
		byID[accountStats.ProviderID] = accountStats.Windows
	}
	result := &pb.ListSubtitleProvidersResponse{Providers: make([]*pb.SubtitleProvider, 0, len(accounts))}
	for _, account := range accounts {
		view := encodeProvider(account)
		for _, window := range byID[account.ID] {
			view.Stats = append(view.Stats, &pb.SubtitleProviderStats{
				Days: int32(window.Days), Calls: window.Calls, Failures: window.Failures, //nolint:gosec // Domain windows are 1, 7, 30 and 90 days.
			})
		}
		result.Providers = append(result.Providers, view)
	}
	return result, nil
}

// CreateSubtitleProvider adds an account with the supplied settings.
func (s *Service) CreateSubtitleProvider(ctx context.Context, req *pb.CreateSubtitleProviderRequest) (*pb.CreateSubtitleProviderResponse, error) {
	config, err := s.providers.Create(ctx, providers.Kind(req.GetKind()), providers.Change{
		Name: new(req.GetName()), Priority: new(req.GetPriority()), Enabled: new(req.GetEnabled()),
		Settings: &providers.Settings{UseHash: req.GetUseHash()}, Credentials: decodeCredentials(req.GetCredentials()),
	})
	if err != nil {
		return nil, providerError(err, "could not create subtitle provider")
	}
	return &pb.CreateSubtitleProviderResponse{Provider: encodeProvider(config)}, nil
}

// UpdateSubtitleProvider changes only the supplied account fields.
func (s *Service) UpdateSubtitleProvider(ctx context.Context, req *pb.UpdateSubtitleProviderRequest) (*pb.UpdateSubtitleProviderResponse, error) {
	change := providers.Change{
		Name: req.Name, Priority: req.Priority, Enabled: req.Enabled, Credentials: decodeCredentials(req.GetCredentials()),
	}
	if req.UseHash != nil {
		change.Settings = &providers.Settings{UseHash: req.GetUseHash()}
	}
	config, err := s.providers.Update(ctx, req.GetId(), change)
	if err != nil {
		return nil, providerError(err, "could not update subtitle provider")
	}
	return &pb.UpdateSubtitleProviderResponse{Provider: encodeProvider(config)}, nil
}

// DeleteSubtitleProvider removes an account and its call history.
func (s *Service) DeleteSubtitleProvider(ctx context.Context, req *pb.DeleteSubtitleProviderRequest) (*pb.DeleteSubtitleProviderResponse, error) {
	if err := s.providers.Delete(ctx, req.GetId()); err != nil {
		return nil, providerError(err, "could not delete subtitle provider")
	}
	return &pb.DeleteSubtitleProviderResponse{}, nil
}

// TestSubtitleProvider tests the saved account and reports only its classified outcome.
func (s *Service) TestSubtitleProvider(ctx context.Context, req *pb.TestSubtitleProviderRequest) (*pb.TestSubtitleProviderResponse, error) {
	outcome, err := s.providers.Test(ctx, req.GetId())
	if err != nil {
		return nil, providerError(err, "could not test subtitle provider")
	}
	return &pb.TestSubtitleProviderResponse{Attempted: outcome.Attempted, Failure: string(outcome.Failure)}, nil
}

func decodeCredentials(input *pb.SubtitleProviderCredentials) *providers.Credentials {
	if input == nil {
		return nil
	}
	return &providers.Credentials{APIKey: input.GetApiKey(), Username: input.GetUsername(), Password: input.GetPassword()}
}

func encodeProvider(config providers.Config) *pb.SubtitleProvider {
	return &pb.SubtitleProvider{
		Id: config.ID, Kind: string(config.Kind), Name: config.Name, Enabled: config.Enabled,
		Priority: config.Priority, UseHash: config.Settings.UseHash, HasCredentials: config.HasCredentials,
	}
}

func providerError(err error, fallback string) error {
	switch {
	case errors.Is(err, providers.ErrNameTaken):
		return rpcerror.New(connect.CodeAlreadyExists, "subtitle_provider_name_taken", "subtitle provider name is already in use", nil)
	case errors.Is(err, providers.ErrInvalid):
		return rpcerror.New(connect.CodeInvalidArgument, "subtitle_provider_configuration_invalid", "invalid subtitle provider configuration", nil)
	case errors.Is(err, providers.ErrNotFound):
		return rpcerror.New(connect.CodeNotFound, "subtitle_provider_not_found", "subtitle provider not found", nil)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, "request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, "request deadline exceeded")
	default:
		return connect.NewError(connect.CodeInternal, fallback)
	}
}
