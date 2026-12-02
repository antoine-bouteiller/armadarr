package server

import (
	"context"

	"connectrpc.com/connect/v2"

	armadarrv1 "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

// HealthService returns the built-in health handler.
func HealthService() Service {
	return func(s *connect.Server) { armadarrv1connect.RegisterHealthServiceHandler(s, healthServer{}) }
}

type healthServer struct{}

func (healthServer) Check(context.Context, *armadarrv1.CheckRequest) (*armadarrv1.CheckResponse, error) {
	return &armadarrv1.CheckResponse{Status: armadarrv1.Status_STATUS_OK}, nil
}
