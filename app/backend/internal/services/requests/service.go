// Package requests serves public discovery and the private request administration API.
package requests

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/auth"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/requests"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/users"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

// Service delegates both request services to the same domain.
type Service struct{ domain *core.Requests }

// New builds the request handlers.
func New(domain *core.Requests) *Service { return &Service{domain: domain} }

// Register mounts both services; the listener allowlist controls which are reachable.
func (s *Service) Register(server *connect.Server) {
	armadarrv1connect.RegisterRequestServiceHandler(server, s)
	armadarrv1connect.RegisterRequestAdminServiceHandler(server, s)
}

func caller(ctx context.Context) core.Caller {
	identity, _ := auth.FromContext(ctx)
	return core.Caller{Login: identity.Login, Admin: identity.Surface == auth.Private}
}

// ListDiscover returns the annotated Discover lists.
func (s *Service) ListDiscover(ctx context.Context, _ *pb.ListDiscoverRequest) (*pb.ListDiscoverResponse, error) {
	rows, err := s.domain.ListDiscover(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.ListDiscoverResponse{Rows: encodeDiscover(rows)}, nil
}

// GetTitle reads the public title page.
func (s *Service) GetTitle(ctx context.Context, req *pb.GetTitleRequest) (*pb.GetTitleResponse, error) {
	title, err := s.domain.GetTitle(ctx, titleKey(req.GetKind(), req.GetTmdbId()), req.GetLocale())
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.GetTitleResponse{Title: encodeTitle(title)}, nil
}

// CreateRequest stores a request, approving it on submit when permitted.
func (s *Service) CreateRequest(ctx context.Context, req *pb.CreateRequestRequest) (*pb.CreateRequestResponse, error) {
	item, err := s.domain.Create(ctx, caller(ctx), titleKey(req.GetKind(), req.GetTmdbId()), req.GetSeasons(), core.Placement{})
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.CreateRequestResponse{Request: encodeItem(item)}, nil
}

// ListMyRequests returns the caller's request history.
func (s *Service) ListMyRequests(ctx context.Context, _ *pb.ListMyRequestsRequest) (*pb.ListMyRequestsResponse, error) {
	items, err := s.domain.ListMyRequests(ctx, caller(ctx))
	if err != nil {
		return nil, rpcError(err)
	}
	res := &pb.ListMyRequestsResponse{}
	for _, item := range items {
		res.Requests = append(res.Requests, encodeItem(item))
	}
	return res, nil
}

// WithdrawRequest deletes a pending request owned by the caller.
func (s *Service) WithdrawRequest(ctx context.Context, req *pb.WithdrawRequestRequest) (*pb.WithdrawRequestResponse, error) {
	return emptyResponse[pb.WithdrawRequestResponse](s.domain.Withdraw(ctx, req.GetId(), caller(ctx)))
}

// SearchGlobal returns ranked movies, series and people.
func (s *Service) SearchGlobal(ctx context.Context, req *pb.SearchGlobalRequest) (*pb.SearchGlobalResponse, error) {
	rows, err := s.domain.SearchGlobal(ctx, req.GetQuery())
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.SearchGlobalResponse{Rows: encodeSearch(rows)}, nil
}

// ListPersonTitles returns a person's ranked titles.
func (s *Service) ListPersonTitles(ctx context.Context, req *pb.ListPersonTitlesRequest) (*pb.ListPersonTitlesResponse, error) {
	name, titles, err := s.domain.ListPersonTitles(ctx, req.GetPersonId())
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.ListPersonTitlesResponse{Name: name, Titles: encodeSearch(titles)}, nil
}

// GetPlacement returns the catalog ID or placement defaults.
func (s *Service) GetPlacement(ctx context.Context, req *pb.GetPlacementRequest) (*pb.GetPlacementResponse, error) {
	id, defaults, err := s.domain.RequestPlacement(ctx, titleKey(req.GetKind(), req.GetTmdbId()))
	if err != nil {
		return nil, rpcError(err)
	}
	if id != 0 {
		return &pb.GetPlacementResponse{Placement: &pb.GetPlacementResponse_LibraryId{LibraryId: id}}, nil
	}
	return &pb.GetPlacementResponse{Placement: &pb.GetPlacementResponse_Defaults{Defaults: &pb.TitlePlacement{RootFolderId: defaults.RootFolderID, QualityProfileId: defaults.QualityProfileID}}}, nil
}

// CreateApprovedRequest adds a title on behalf of the authenticated admin.
func (s *Service) CreateApprovedRequest(ctx context.Context, req *pb.CreateApprovedRequestRequest) (*pb.CreateApprovedRequestResponse, error) {
	placement := core.Placement{RootFolderID: req.GetRootFolderId(), QualityProfileID: req.GetQualityProfileId()}
	item, err := s.domain.Create(ctx, caller(ctx), titleKey(req.GetKind(), req.GetTmdbId()), req.GetSeasons(), placement)
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.CreateApprovedRequestResponse{Request: encodeItem(item)}, nil
}

// ListRequests includes all requests and their requester and deciding admin.
func (s *Service) ListRequests(ctx context.Context, _ *pb.ListRequestsRequest) (*pb.ListRequestsResponse, error) {
	items, err := s.domain.ListRequests(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	res := &pb.ListRequestsResponse{}
	for _, item := range items {
		res.Requests = append(res.Requests, &pb.AdminMediaRequest{Request: encodeItem(item), Requester: item.Requester, DecidedBy: item.DecidedBy})
	}
	return res, nil
}

// ApproveRequest adds and approves one pending request.
func (s *Service) ApproveRequest(ctx context.Context, req *pb.ApproveRequestRequest) (*pb.ApproveRequestResponse, error) {
	placement := core.Placement{RootFolderID: req.GetRootFolderId(), QualityProfileID: req.GetQualityProfileId()}
	return emptyResponse[pb.ApproveRequestResponse](s.domain.Approve(ctx, req.GetId(), caller(ctx).Login, placement))
}

// DeclineRequest declines one pending request.
func (s *Service) DeclineRequest(ctx context.Context, req *pb.DeclineRequestRequest) (*pb.DeclineRequestResponse, error) {
	return emptyResponse[pb.DeclineRequestResponse](s.domain.Decline(ctx, req.GetId(), caller(ctx).Login))
}

// ListUsers reports account preferences and request counts.
func (s *Service) ListUsers(ctx context.Context, _ *pb.ListUsersRequest) (*pb.ListUsersResponse, error) {
	accounts, err := s.domain.ListUsers(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.ListUsersResponse{Users: encodeUsers(accounts)}, nil
}

// UpdateUser changes the account auto-approval preference for future requests.
func (s *Service) UpdateUser(ctx context.Context, req *pb.UpdateUserRequest) (*pb.UpdateUserResponse, error) {
	return emptyResponse[pb.UpdateUserResponse](s.domain.UpdateUser(ctx, req.GetId(), req.GetAutoApprove()))
}

// GetRequestDefaults reads the auto-approval default for new accounts.
func (s *Service) GetRequestDefaults(ctx context.Context, _ *pb.GetRequestDefaultsRequest) (*pb.GetRequestDefaultsResponse, error) {
	defaults, err := s.domain.Defaults(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.GetRequestDefaultsResponse{Defaults: &pb.RequestDefaults{AutoApprove: defaults.AutoApprove}}, nil
}

// UpdateRequestDefaults changes the auto-approval default for new accounts.
func (s *Service) UpdateRequestDefaults(ctx context.Context, req *pb.UpdateRequestDefaultsRequest) (*pb.UpdateRequestDefaultsResponse, error) {
	if req.GetDefaults() == nil {
		return nil, rpcError(library.ErrInvalidArgument)
	}
	return emptyResponse[pb.UpdateRequestDefaultsResponse](s.domain.UpdateDefaults(ctx, core.Defaults{AutoApprove: req.GetDefaults().GetAutoApprove()}))
}

func emptyResponse[T any](err error) (*T, error) {
	if err != nil {
		return nil, rpcError(err)
	}
	return new(T), nil
}

func rpcError(err error) error {
	var conflict *library.EpisodeNumberConflict
	var provider *library.MetadataError
	var code connect.Code
	var message string
	switch {
	case errors.Is(err, library.ErrInvalidArgument):
		code, message = connect.CodeInvalidArgument, "invalid request"
	case errors.Is(err, library.ErrNotFound), errors.Is(err, users.ErrNotFound):
		code, message = connect.CodeNotFound, "not found"
	case errors.Is(err, library.ErrAlreadyExists):
		code, message = connect.CodeAlreadyExists, "title or season is already requested or in the library"
	case errors.Is(err, library.ErrFailedPrecondition), errors.Is(err, library.ErrNoTVDBID), errors.Is(err, library.ErrTVDBIDInUse), errors.As(err, &conflict):
		code, message = connect.CodeFailedPrecondition, "request precondition failed"
	case errors.Is(err, context.Canceled):
		code, message = connect.CodeCanceled, "request canceled"
	case errors.Is(err, context.DeadlineExceeded) && !errors.As(err, &provider):
		code, message = connect.CodeDeadlineExceeded, "request deadline exceeded"
	case errors.As(err, &provider):
		code, message = connect.CodeUnavailable, "metadata provider unavailable"
	default:
		code, message = connect.CodeInternal, "could not complete request"
	}
	return connect.NewError(code, message)
}
