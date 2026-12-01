package server

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/auth"
	armadarrv1 "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

// SessionService returns the built-in session handler.
func SessionService() Service {
	p, h := armadarrv1connect.NewSessionServiceHandler(sessionServer{})
	return Service{Name: armadarrv1connect.SessionServiceName, Path: p, Handler: h}
}

type sessionServer struct{}

func (sessionServer) GetSession(ctx context.Context, _ *connect.Request[armadarrv1.GetSessionRequest]) (*connect.Response[armadarrv1.GetSessionResponse], error) {
	identity, _ := auth.FromContext(ctx)
	var surface armadarrv1.Surface
	switch identity.Surface {
	case auth.Public:
		surface = armadarrv1.Surface_SURFACE_PUBLIC
	case auth.Private:
		surface = armadarrv1.Surface_SURFACE_PRIVATE
	default:
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("no verified identity"))
	}
	return connect.NewResponse(&armadarrv1.GetSessionResponse{Surface: surface, Login: identity.Login}), nil
}
