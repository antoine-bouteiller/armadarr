// Package subtitleproviders serves private subtitle provider account settings and statistics.
package subtitleproviders

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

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

// ListSubtitleProviders lists the built-in accounts in driver priority order.
func (s *Service) ListSubtitleProviders(ctx context.Context, _ *pb.ListSubtitleProvidersRequest) (*pb.ListSubtitleProvidersResponse, error) {
	accounts, err := s.providers.List(ctx)
	if err != nil {
		return nil, providerError(err, "could not list subtitle providers")
	}
	result := &pb.ListSubtitleProvidersResponse{Providers: make([]*pb.SubtitleProvider, 0, len(accounts))}
	for _, account := range accounts {
		result.Providers = append(result.Providers, encodeProvider(account))
	}
	return result, nil
}

// UpdateSubtitleProvider changes only the supplied account fields.
func (s *Service) UpdateSubtitleProvider(ctx context.Context, req *pb.UpdateSubtitleProviderRequest) (*pb.UpdateSubtitleProviderResponse, error) {
	change := providers.Change{Enabled: req.Enabled}
	if settings := req.GetSettings(); settings != nil {
		openSubtitles := settings.GetOpenSubtitlesCom()
		if openSubtitles == nil {
			return nil, providerError(providers.ErrInvalid, "could not update subtitle provider")
		}
		change.Settings = &providers.Settings{UseHash: openSubtitles.GetUseHash()}
	}
	switch credential := req.GetCredentialChange().(type) {
	case *pb.UpdateSubtitleProviderRequest_Credentials:
		input := credential.Credentials
		change.Credentials = &providers.Credentials{APIKey: input.GetApiKey(), Username: input.GetUsername(), Password: input.GetPassword()}
	case *pb.UpdateSubtitleProviderRequest_ClearCredentials:
		change.ClearCredentials = true
	}
	config, err := s.providers.Update(ctx, req.GetId(), change)
	if err != nil {
		return nil, providerError(err, "could not update subtitle provider")
	}
	return &pb.UpdateSubtitleProviderResponse{Provider: encodeProvider(config)}, nil
}

// TestSubtitleProvider tests the saved account and reports only its classified outcome.
func (s *Service) TestSubtitleProvider(ctx context.Context, req *pb.TestSubtitleProviderRequest) (*pb.TestSubtitleProviderResponse, error) {
	outcome, err := s.providers.Test(ctx, req.GetId())
	if err != nil {
		return nil, providerError(err, "could not test subtitle provider")
	}
	result := &pb.TestSubtitleProviderResponse{Failure: encodeFailure(outcome.Failure)}
	if outcome.Attempted {
		result.Elapsed = durationpb.New(outcome.Elapsed)
	}
	return result, nil
}

// GetSubtitleProviderStats returns call aggregates for the selected rolling period.
func (s *Service) GetSubtitleProviderStats(ctx context.Context, req *pb.GetSubtitleProviderStatsRequest) (*pb.GetSubtitleProviderStatsResponse, error) {
	days := req.GetDays()
	switch days {
	case 1, 7, 30, 90:
	default:
		return nil, rpcerror.New(connect.CodeInvalidArgument, "subtitle_provider_stats_period_invalid", "days must be 1, 7, 30 or 90", nil)
	}
	stats, err := s.providers.Stats(ctx, time.Now().Add(-time.Duration(days)*24*time.Hour))
	if err != nil {
		return nil, providerError(err, "could not read subtitle provider statistics")
	}
	result := &pb.GetSubtitleProviderStatsResponse{Stats: make([]*pb.SubtitleProviderStats, 0, len(stats))}
	for _, row := range stats {
		result.Stats = append(result.Stats, &pb.SubtitleProviderStats{
			ProviderId: row.ProviderID, Searches: row.Searches, Downloads: row.Downloads, Failures: row.Failures,
			MeanResponse: durationpb.New(row.MeanResponse),
		})
	}
	return result, nil
}

func encodeProvider(config providers.Config) *pb.SubtitleProvider {
	view := &pb.SubtitleProvider{Id: config.ID, Name: config.Name, Enabled: config.Enabled, HasCredentials: config.HasCredentials, Username: config.Username}
	switch config.Kind {
	case providers.OpenSubtitlesCom:
		view.Kind = pb.SubtitleProviderKind_SUBTITLE_PROVIDER_KIND_OPEN_SUBTITLES_COM
		view.Settings = &pb.SubtitleProviderSettings{Kind: &pb.SubtitleProviderSettings_OpenSubtitlesCom{
			OpenSubtitlesCom: &pb.OpenSubtitlesComSettings{UseHash: config.Settings.UseHash},
		}}
	case providers.Gestdown:
		view.Kind = pb.SubtitleProviderKind_SUBTITLE_PROVIDER_KIND_GESTDOWN
	}
	if !config.BackoffUntil.IsZero() {
		view.BackoffUntil = timestamppb.New(config.BackoffUntil)
	}
	if !config.QuotaUntil.IsZero() {
		view.QuotaUntil = timestamppb.New(config.QuotaUntil)
	}
	return view
}

func encodeFailure(failure providers.Failure) pb.SubtitleProviderFailure {
	switch failure {
	case providers.Unreachable:
		return pb.SubtitleProviderFailure_SUBTITLE_PROVIDER_FAILURE_UNREACHABLE
	case providers.Unauthorized:
		return pb.SubtitleProviderFailure_SUBTITLE_PROVIDER_FAILURE_UNAUTHORIZED
	case providers.RateLimited:
		return pb.SubtitleProviderFailure_SUBTITLE_PROVIDER_FAILURE_RATE_LIMITED
	case providers.QuotaExceeded:
		return pb.SubtitleProviderFailure_SUBTITLE_PROVIDER_FAILURE_QUOTA_EXCEEDED
	case providers.Blocked:
		return pb.SubtitleProviderFailure_SUBTITLE_PROVIDER_FAILURE_BLOCKED
	case providers.InvalidResponse:
		return pb.SubtitleProviderFailure_SUBTITLE_PROVIDER_FAILURE_INVALID_RESPONSE
	default:
		return pb.SubtitleProviderFailure_SUBTITLE_PROVIDER_FAILURE_UNSPECIFIED
	}
}

func providerError(err error, fallback string) error {
	switch {
	case errors.Is(err, providers.ErrPrecondition):
		return rpcerror.New(connect.CodeFailedPrecondition, "subtitle_provider_credentials_required", "OpenSubtitles.com requires saved credentials", nil)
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
