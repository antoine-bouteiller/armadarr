// Package subtitletranslation serves private subtitle translation provider settings and statistics.
package subtitletranslation

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/translate"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
)

// Service exposes the translation providers without the Gemini key.
type Service struct{ providers *translate.Providers }

// New builds the translation provider service.
func New(domain *translate.Providers) *Service { return &Service{providers: domain} }

// Register mounts the translation provider service on the private server.
func (s *Service) Register(server *connect.Server) {
	armadarrv1connect.RegisterSubtitleTranslationServiceHandler(server, s)
}

// ListTranslationProviders lists the built-in providers in the order they run.
func (s *Service) ListTranslationProviders(ctx context.Context, _ *pb.ListTranslationProvidersRequest) (*pb.ListTranslationProvidersResponse, error) {
	providers, err := s.providers.List(ctx)
	if err != nil {
		return nil, providerError(err, "could not list translation providers")
	}
	result := &pb.ListTranslationProvidersResponse{}
	for _, provider := range providers {
		result.Providers = append(result.Providers, encodeProvider(provider))
	}
	return result, nil
}

// UpdateTranslationProvider changes only the supplied fields of one provider.
func (s *Service) UpdateTranslationProvider(ctx context.Context, req *pb.UpdateTranslationProviderRequest) (*pb.UpdateTranslationProviderResponse, error) {
	change := translate.Change{Enabled: req.Enabled, Model: req.Model}
	switch key := req.GetApiKeyChange().(type) {
	case *pb.UpdateTranslationProviderRequest_ApiKey:
		change.APIKey = &key.ApiKey
	case *pb.UpdateTranslationProviderRequest_ClearApiKey:
		change.ClearAPIKey = true
	}
	provider, err := s.providers.Update(ctx, decodeKind(req.GetKind()), change)
	if err != nil {
		return nil, providerError(err, "could not update translation provider")
	}
	return &pb.UpdateTranslationProviderResponse{Provider: encodeProvider(provider)}, nil
}

// TestTranslationProvider translates a sample and reports only its classified outcome.
func (s *Service) TestTranslationProvider(ctx context.Context, req *pb.TestTranslationProviderRequest) (*pb.TestTranslationProviderResponse, error) {
	outcome, err := s.providers.Test(ctx, decodeKind(req.GetKind()))
	if err != nil {
		return nil, providerError(err, "could not test translation provider")
	}
	return &pb.TestTranslationProviderResponse{Failure: encodeFailure(outcome.Failure), Elapsed: durationpb.New(outcome.Elapsed)}, nil
}

// GetTranslationProviderStats returns call aggregates for the selected rolling period.
func (s *Service) GetTranslationProviderStats(ctx context.Context, req *pb.GetTranslationProviderStatsRequest) (*pb.GetTranslationProviderStatsResponse, error) {
	days := req.GetDays()
	switch days {
	case 1, 7, 30, 90:
	default:
		return nil, rpcerror.New(connect.CodeInvalidArgument, "translation_provider_stats_period_invalid", "days must be 1, 7, 30 or 90", nil)
	}
	stats, err := s.providers.Stats(ctx, time.Now().Add(-time.Duration(days)*24*time.Hour))
	if err != nil {
		return nil, providerError(err, "could not read translation provider statistics")
	}
	result := &pb.GetTranslationProviderStatsResponse{}
	for _, row := range stats {
		result.Stats = append(result.Stats, &pb.TranslationProviderStats{
			Kind: encodeKind(row.Kind), Translations: row.Translations, Failures: row.Failures, MeanResponse: durationpb.New(row.MeanResponse),
		})
	}
	return result, nil
}

func encodeProvider(provider translate.Provider) *pb.TranslationProvider {
	view := &pb.TranslationProvider{
		Kind: encodeKind(provider.Kind), Name: provider.Name, Enabled: provider.Enabled, Model: provider.Model, HasApiKey: provider.HasAPIKey,
	}
	if !provider.BackoffUntil.IsZero() {
		view.BackoffUntil = timestamppb.New(provider.BackoffUntil)
	}
	return view
}

func encodeKind(kind translate.Kind) pb.TranslationProviderKind {
	switch kind {
	case translate.Gemini:
		return pb.TranslationProviderKind_TRANSLATION_PROVIDER_KIND_GEMINI
	case translate.GoogleTranslate:
		return pb.TranslationProviderKind_TRANSLATION_PROVIDER_KIND_GOOGLE_TRANSLATE
	default:
		return pb.TranslationProviderKind_TRANSLATION_PROVIDER_KIND_UNSPECIFIED
	}
}

func decodeKind(kind pb.TranslationProviderKind) translate.Kind {
	switch kind {
	case pb.TranslationProviderKind_TRANSLATION_PROVIDER_KIND_GEMINI:
		return translate.Gemini
	case pb.TranslationProviderKind_TRANSLATION_PROVIDER_KIND_GOOGLE_TRANSLATE:
		return translate.GoogleTranslate
	default:
		return ""
	}
}

func encodeFailure(failure translate.Failure) pb.TranslationProviderFailure {
	switch failure {
	case translate.Unreachable:
		return pb.TranslationProviderFailure_TRANSLATION_PROVIDER_FAILURE_UNREACHABLE
	case translate.Unauthorized:
		return pb.TranslationProviderFailure_TRANSLATION_PROVIDER_FAILURE_UNAUTHORIZED
	case translate.RateLimited:
		return pb.TranslationProviderFailure_TRANSLATION_PROVIDER_FAILURE_RATE_LIMITED
	case translate.Blocked:
		return pb.TranslationProviderFailure_TRANSLATION_PROVIDER_FAILURE_BLOCKED
	case translate.InvalidResponse:
		return pb.TranslationProviderFailure_TRANSLATION_PROVIDER_FAILURE_INVALID_RESPONSE
	default:
		return pb.TranslationProviderFailure_TRANSLATION_PROVIDER_FAILURE_UNSPECIFIED
	}
}

func providerError(err error, fallback string) error {
	switch {
	case errors.Is(err, translate.ErrPrecondition):
		return rpcerror.New(connect.CodeFailedPrecondition, "translation_provider_credentials_required", "Gemini requires a saved API key and model", nil)
	case errors.Is(err, translate.ErrInvalid):
		return rpcerror.New(connect.CodeInvalidArgument, "translation_provider_configuration_invalid", "invalid translation provider configuration", nil)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, "request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, "request deadline exceeded")
	default:
		return connect.NewError(connect.CodeInternal, fallback)
	}
}
