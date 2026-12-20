// Package plex serves Plex settings on the private admin surface.
package plex

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/timestamppb"

	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/plex"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
)

// Service exposes the Plex link and target choices without their credentials.
type Service struct{ domain *core.Domain }

// New builds the Plex settings handlers.
func New(domain *core.Domain) *Service { return &Service{domain: domain} }

// Register mounts the Plex settings service; the public listener's allowlist excludes it.
func (s *Service) Register(server *connect.Server) {
	armadarrv1connect.RegisterPlexServiceHandler(server, s)
}

// GetPlex returns the saved link, if any.
func (s *Service) GetPlex(ctx context.Context, _ *pb.GetPlexRequest) (*pb.GetPlexResponse, error) {
	link, err := s.domain.Get(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.GetPlexResponse{Link: encodeLink(link)}, nil
}

// StartPlexLink starts a new Plex sign-in attempt.
func (s *Service) StartPlexLink(ctx context.Context, _ *pb.StartPlexLinkRequest) (*pb.StartPlexLinkResponse, error) {
	attempt, err := s.domain.Start(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.StartPlexLinkResponse{
		AuthUrl: attempt.AuthURL, PinId: attempt.PINID, ExpiresAt: timestamppb.New(attempt.ExpiresAt),
	}, nil
}

// CheckPlexLink reports whether the pending sign-in completed.
func (s *Service) CheckPlexLink(ctx context.Context, req *pb.CheckPlexLinkRequest) (*pb.CheckPlexLinkResponse, error) {
	link, linked, err := s.domain.Check(ctx, req.GetPinId())
	if err != nil {
		return nil, rpcError(err)
	}
	if !linked {
		return &pb.CheckPlexLinkResponse{}, nil
	}
	return &pb.CheckPlexLinkResponse{Linked: true, Link: encodeLink(link)}, nil
}

// ListPlexTargets lists owned servers and Home users for the current account.
func (s *Service) ListPlexTargets(ctx context.Context, _ *pb.ListPlexTargetsRequest) (*pb.ListPlexTargetsResponse, error) {
	targets, err := s.domain.Targets(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	res := &pb.ListPlexTargetsResponse{SelectedServer: targets.SelectedServer, SelectedUser: targets.SelectedUser}
	for _, server := range targets.Servers {
		res.Servers = append(res.Servers, &pb.PlexServer{MachineIdentifier: server.MachineIdentifier, Name: server.Name})
	}
	for _, user := range targets.Users {
		res.Users = append(res.Users, &pb.PlexUser{Uuid: user.UUID, Title: user.Title, Owner: user.Owner, Protected: user.Protected})
	}
	return res, nil
}

// SelectPlexTarget saves the server and Home user selected by the admin.
func (s *Service) SelectPlexTarget(ctx context.Context, req *pb.SelectPlexTargetRequest) (*pb.SelectPlexTargetResponse, error) {
	link, err := s.domain.Select(ctx, req.GetMachineIdentifier(), req.GetUserUuid(), req.GetPin())
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.SelectPlexTargetResponse{Link: encodeLink(link)}, nil
}

// UnlinkPlex clears the saved link and its applied state.
func (s *Service) UnlinkPlex(ctx context.Context, _ *pb.UnlinkPlexRequest) (*pb.UnlinkPlexResponse, error) {
	if err := s.domain.Unlink(ctx); err != nil {
		return nil, rpcError(err)
	}
	return &pb.UnlinkPlexResponse{}, nil
}

func encodeLink(link core.Link) *pb.PlexLink {
	view := &pb.PlexLink{AccountLinked: link.AccountLinked, ServerName: link.ServerName, UserTitle: link.UserTitle}
	if !link.LinkedAt.IsZero() {
		view.LinkedAt = timestamppb.New(link.LinkedAt)
	}
	return view
}

func rpcError(err error) error {
	switch {
	case errors.Is(err, core.ErrNotFound):
		return rpcerror.New(connect.CodeNotFound, "plex_link_replaced", "Plex link attempt not found", nil)
	case errors.Is(err, core.ErrFailedPrecondition):
		return rpcerror.New(connect.CodeFailedPrecondition, "plex_link_precondition", "Plex link precondition failed", nil)
	case errors.Is(err, core.ErrInvalidArgument):
		return rpcerror.New(connect.CodeInvalidArgument, "plex_selection_invalid", "invalid Plex target or PIN", nil)
	case errors.Is(err, core.ErrUnavailable):
		return rpcerror.New(connect.CodeUnavailable, "plex_unavailable", "Plex is unavailable", nil)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, "request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, "request deadline exceeded")
	default:
		// Domain and transport errors may hold credential material or internal details.
		return connect.NewError(connect.CodeInternal, "Plex service failed")
	}
}
