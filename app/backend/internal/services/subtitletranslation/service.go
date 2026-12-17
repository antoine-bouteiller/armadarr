// Package subtitletranslation serves private subtitle translation settings.
package subtitletranslation

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
)

// Service exposes the operator view of the saved translation settings.
type Service struct{ store *settings.TranslationStore }

// New builds the translation settings service.
func New(store *settings.TranslationStore) *Service { return &Service{store: store} }

// Register mounts the translation settings service on the private server.
func (s *Service) Register(server *connect.Server) {
	armadarrv1connect.RegisterSubtitleTranslationServiceHandler(server, s)
}

// GetTranslationSettings reads the engine settings without returning the Gemini key.
func (s *Service) GetTranslationSettings(ctx context.Context, _ *pb.GetTranslationSettingsRequest) (*pb.GetTranslationSettingsResponse, error) {
	view, err := s.store.Get(ctx)
	if err != nil {
		return nil, settingsError(err, "could not read subtitle translation settings")
	}
	return &pb.GetTranslationSettingsResponse{Settings: encodeSettings(view)}, nil
}

// UpdateTranslationSettings replaces engine settings, retaining an omitted key.
func (s *Service) UpdateTranslationSettings(ctx context.Context, req *pb.UpdateTranslationSettingsRequest) (*pb.UpdateTranslationSettingsResponse, error) {
	view, err := s.store.Update(ctx, settings.TranslationUpdate{
		GoogleWebPriority: int(req.GetGoogleWebPriority()), GeminiPriority: int(req.GetGeminiPriority()),
		GeminiModel: req.GetGeminiModel(), GeminiAPIKey: req.GeminiApiKey,
	})
	if err != nil {
		return nil, settingsError(err, "could not update subtitle translation settings")
	}
	return &pb.UpdateTranslationSettingsResponse{Settings: encodeSettings(view)}, nil
}

func encodeSettings(view settings.TranslationSettings) *pb.TranslationSettings {
	return &pb.TranslationSettings{
		GoogleWebPriority: int32(view.GoogleWebPriority), GeminiPriority: int32(view.GeminiPriority), //nolint:gosec // Settings are saved from int32 request fields.
		GeminiModel: view.GeminiModel, GeminiApiKeySet: view.GeminiAPIKeySet,
	}
}

func settingsError(err error, fallback string) error {
	switch {
	case errors.Is(err, settings.ErrInvalidTranslationSettings):
		return rpcerror.New(connect.CodeInvalidArgument, "subtitle_translation_settings_invalid", "invalid subtitle translation settings", nil)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, "request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, "request deadline exceeded")
	default:
		return connect.NewError(connect.CodeInternal, fallback)
	}
}
