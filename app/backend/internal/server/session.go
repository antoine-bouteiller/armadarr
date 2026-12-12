package server

import (
	"context"
	"log/slog"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/auth"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/users"
	armadarrv1 "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
)

// SessionService returns the built-in session handler.
func SessionService(accounts *users.Store, defaultAutoApprove func(context.Context) (bool, error)) Service {
	return func(s *connect.Server) {
		armadarrv1connect.RegisterSessionServiceHandler(s, sessionServer{accounts: accounts, defaultAutoApprove: defaultAutoApprove})
	}
}

type sessionServer struct {
	accounts           *users.Store
	defaultAutoApprove func(context.Context) (bool, error)
}

func (s sessionServer) GetSession(ctx context.Context, _ *armadarrv1.GetSessionRequest) (*armadarrv1.GetSessionResponse, error) {
	identity, _ := auth.FromContext(ctx)
	var surface armadarrv1.Surface
	switch identity.Surface {
	case auth.Public:
		surface = armadarrv1.Surface_SURFACE_PUBLIC
	case auth.Private:
		surface = armadarrv1.Surface_SURFACE_PRIVATE
	default:
		return nil, rpcerror.New(connect.CodeUnauthenticated, "no_verified_identity", "no verified identity", nil)
	}
	res := &armadarrv1.GetSessionResponse{Surface: surface, Login: identity.Login}
	if email := users.EmailForLogin(identity.Login, identity.Surface == auth.Public); email != "" {
		locale, err := s.accounts.Locale(ctx, email)
		res.LocaleEditable = true
		if err != nil {
			slog.ErrorContext(ctx, "could not read locale", "error", err)
		} else {
			res.Locale = locale
		}
	}
	return res, nil
}

func (s sessionServer) UpdateLocale(ctx context.Context, req *armadarrv1.UpdateLocaleRequest) (*armadarrv1.UpdateLocaleResponse, error) {
	identity, ok := auth.FromContext(ctx)
	if !ok {
		return nil, rpcerror.New(connect.CodeUnauthenticated, "no_verified_identity", "no verified identity", nil)
	}
	locale := req.GetLocale()
	switch locale {
	case "", "en", "fr":
	default:
		return nil, rpcerror.New(connect.CodeInvalidArgument, "unsupported_locale", "unsupported interface locale", nil)
	}
	email := users.EmailForLogin(identity.Login, identity.Surface == auth.Public)
	if email == "" {
		return nil, rpcerror.New(connect.CodeFailedPrecondition, "locale_not_stored", "the locale cannot be stored for this login", nil)
	}
	if err := s.accounts.UpdateLocale(ctx, email, locale, func() (bool, error) { return s.defaultAutoApprove(ctx) }); err != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not update locale")
	}
	return &armadarrv1.UpdateLocaleResponse{}, nil
}
