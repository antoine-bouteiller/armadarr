// Package subtitles serves the subtitle overview and file actions.
package subtitles

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/check"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/providers"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/internal/subtitlewire"
)

type domain interface {
	ListMissing(context.Context) ([]core.MissingFile, error)
	Search(context.Context, int32) ([]library.SubtitleFile, error)
	Check(context.Context, int32) (check.Result, error)
	Review(context.Context, int32, library.FileIdentity, bool) error
	Delete(context.Context, int32, library.FileIdentity) error
}

var _ domain = (*core.Service)(nil)

// Service serves subtitle operations from the domain.
type Service struct {
	domain domain
}

// New builds the subtitle handlers.
func New(domain domain) *Service {
	return &Service{domain: domain}
}

// Register mounts the subtitle service.
func (s *Service) Register(server *connect.Server) {
	armadarrv1connect.RegisterSubtitlesServiceHandler(server, s)
}

// ListMissingSubtitles returns the files with reconciled missing full wants.
func (s *Service) ListMissingSubtitles(ctx context.Context, _ *pb.ListMissingSubtitlesRequest) (*pb.ListMissingSubtitlesResponse, error) {
	files, err := s.domain.ListMissing(ctx)
	if err != nil {
		return nil, rpcError(err, "could not list missing subtitles")
	}
	response := &pb.ListMissingSubtitlesResponse{Files: make([]*pb.MissingSubtitle, 0, len(files))}
	for _, file := range files {
		kind := pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_UNSPECIFIED
		switch file.Kind {
		case library.MediaMovie:
			kind = pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_MOVIE
		case library.MediaSeries:
			kind = pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_SERIES
		}
		response.Files = append(response.Files, &pb.MissingSubtitle{
			Kind: kind, TmdbId: file.TMDBID, MediaFileId: file.MediaFileID, Title: file.Title,
			Languages: file.Languages, SeasonNumber: file.SeasonNumber, EpisodeNumber: file.EpisodeNumber,
		})
	}
	return response, nil
}

// SearchSubtitles searches for one video and returns the sidecars written by the domain.
func (s *Service) SearchSubtitles(ctx context.Context, req *pb.SearchSubtitlesRequest) (*pb.SearchSubtitlesResponse, error) {
	files, err := s.domain.Search(ctx, req.GetMediaFileId())
	if err != nil {
		return nil, rpcError(err, "could not search subtitles")
	}
	response := &pb.SearchSubtitlesResponse{SubtitleFiles: make([]*pb.LibrarySubtitleFile, 0, len(files))}
	for _, file := range files {
		response.SubtitleFiles = append(response.SubtitleFiles, subtitlewire.Encode(file))
	}
	return response, nil
}

// CheckSubtitle validates one sidecar and returns the stored verdict and checker reason.
func (s *Service) CheckSubtitle(ctx context.Context, req *pb.CheckSubtitleRequest) (*pb.CheckSubtitleResponse, error) {
	result, err := s.domain.Check(ctx, req.GetSubtitleFileId())
	if err != nil {
		return nil, rpcError(err, "could not check subtitle")
	}
	return &pb.CheckSubtitleResponse{Verdict: string(result.Verdict), Reason: result.Reason}, nil
}

// ReviewSubtitle records an explicit decision on the displayed subtitle generation.
func (s *Service) ReviewSubtitle(ctx context.Context, req *pb.ReviewSubtitleRequest) (*pb.ReviewSubtitleResponse, error) {
	generation, err := decodeGeneration(req.GetGeneration())
	if err != nil {
		return nil, err
	}
	if req.Accept == nil {
		return nil, rpcerror.New(connect.CodeInvalidArgument, "library_input_invalid", "subtitle review decision is required", nil)
	}
	if err := s.domain.Review(ctx, req.GetSubtitleFileId(), generation, req.GetAccept()); err != nil {
		return nil, rpcError(err, "could not review subtitle")
	}
	return &pb.ReviewSubtitleResponse{}, nil
}

// DeleteSubtitle removes the displayed subtitle generation.
func (s *Service) DeleteSubtitle(ctx context.Context, req *pb.DeleteSubtitleRequest) (*pb.DeleteSubtitleResponse, error) {
	generation, err := decodeGeneration(req.GetGeneration())
	if err != nil {
		return nil, err
	}
	if err := s.domain.Delete(ctx, req.GetSubtitleFileId(), generation); err != nil {
		return nil, rpcError(err, "could not delete subtitle")
	}
	return &pb.DeleteSubtitleResponse{}, nil
}

func decodeGeneration(generation *pb.SubtitleGeneration) (library.FileIdentity, error) {
	if generation == nil {
		return library.FileIdentity{}, rpcerror.New(connect.CodeInvalidArgument, "library_input_invalid", "subtitle generation is required", nil)
	}
	return library.FileIdentity{
		Device: generation.GetDevice(), Inode: generation.GetInode(), SizeBytes: generation.GetSizeBytes(), MTimeNS: generation.GetMtimeNs(),
	}, nil
}

func rpcError(err error, internalMessage string) error {
	switch {
	case errors.Is(err, providers.ErrUnavailable):
		return rpcerror.New(connect.CodeUnavailable, "subtitle_search_unavailable", err.Error(), nil)
	case errors.Is(err, check.ErrDetectorUnavailable):
		return rpcerror.New(connect.CodeUnavailable, "subtitle_timing_unavailable", err.Error(), nil)
	case errors.Is(err, library.ErrInvalidArgument):
		return rpcerror.New(connect.CodeInvalidArgument, "library_input_invalid", err.Error(), nil)
	case errors.Is(err, library.ErrNotFound):
		return rpcerror.New(connect.CodeNotFound, "library_item_not_found", err.Error(), nil)
	case errors.Is(err, library.ErrFailedPrecondition):
		return rpcerror.New(connect.CodeFailedPrecondition, "library_state_conflict", err.Error(), nil)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, err.Error())
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err.Error())
	default:
		return connect.NewError(connect.CodeInternal, internalMessage)
	}
}
