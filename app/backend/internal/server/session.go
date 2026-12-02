package server

import (
	"context"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/auth"
	armadarrv1 "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

// SessionService returns the built-in session handler.
func SessionService() Service {
	return func(s *connect.Server) { armadarrv1connect.RegisterSessionServiceHandler(s, sessionServer{}) }
}

type sessionServer struct{}

func (sessionServer) GetSession(ctx context.Context, _ *armadarrv1.GetSessionRequest) (*armadarrv1.GetSessionResponse, error) {
	identity, _ := auth.FromContext(ctx)
	var surface armadarrv1.Surface
	switch identity.Surface {
	case auth.Public:
		surface = armadarrv1.Surface_SURFACE_PUBLIC
	case auth.Private:
		surface = armadarrv1.Surface_SURFACE_PRIVATE
	default:
		return nil, connect.NewError(connect.CodeUnauthenticated, "no verified identity")
	}
	return &armadarrv1.GetSessionResponse{Surface: surface, Login: identity.Login}, nil
}
