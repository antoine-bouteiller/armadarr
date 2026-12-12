// Package grabbing serves the private interactive release search and submission RPCs.
package grabbing

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/internal/indexerwire"
)

type interactiveDomain interface {
	Interactive(context.Context, core.Target, indexers.Progress) ([]core.Offer, error)
	SubmitManual(context.Context, core.Target, indexers.Release, []string, *activity.Media) (string, *core.Offer, error)
}

var _ interactiveDomain = (*core.Domain)(nil)

// Service holds search-bound handles for one private listener.
type Service struct {
	domain interactiveDomain
	cache  offerCache
}

// New builds the private grabbing service for the interactive domain.
func New(domain interactiveDomain) *Service {
	return &Service{domain: domain, cache: offerCache{byToken: make(map[string]*cachedOffer)}}
}

// Register mounts both RPCs. Only call it on the private server.
func (s *Service) Register(server *connect.Server) {
	armadarrv1connect.RegisterGrabbingServiceHandler(server, s)
}

// Search streams indexer progress, then scores offers without fetching any torrent and publishes only display fields.
func (s *Service) Search(ctx context.Context, req *pb.SearchRequest, stream armadarrv1connect.GrabbingServiceSearchServerStream) error {
	return s.search(ctx, req, stream.Send)
}

func (s *Service) search(ctx context.Context, req *pb.SearchRequest, send func(*pb.SearchResponse) error) error {
	target, err := decodeTarget(req)
	if err != nil {
		return err
	}
	progress := &searchProgress{send: send}
	offers, err := s.domain.Interactive(ctx, target, progress)
	if err != nil || ctx.Err() != nil {
		return rpcError(ctx, err, "Could not search for releases. Check Issues and try again.")
	}
	if progress.err != nil {
		return progress.err
	}
	results := &pb.SearchResults{Truncated: len(offers) > maxHandles}
	offers = offers[:min(len(offers), maxHandles)]
	handles := s.cache.add(target, offers)
	results.Offers = make([]*pb.GrabOffer, len(offers))
	for i := range offers {
		results.Offers[i] = encodeOffer(handles[i], &offers[i])
	}
	return send(&pb.SearchResponse{Event: &pb.SearchResponse_Results{Results: results}})
}

// searchProgress keeps the first send error; a gone client also cancels the search context.
type searchProgress struct {
	send func(*pb.SearchResponse) error
	err  error
}

func (p *searchProgress) Searching(configs []indexers.Config) {
	started := &pb.SearchStarted{Indexers: make([]*pb.SearchIndexer, len(configs))}
	for i, config := range configs {
		started.Indexers[i] = &pb.SearchIndexer{Id: config.ID, Name: config.Name}
	}
	p.emit(&pb.SearchResponse{Event: &pb.SearchResponse_Started{Started: started}})
}

func (p *searchProgress) Searched(outcome indexers.Outcome) {
	p.emit(&pb.SearchResponse{Event: &pb.SearchResponse_IndexerSearched{IndexerSearched: &pb.SearchIndexerSearched{
		IndexerId: outcome.IndexerID, Failure: indexerwire.EncodeFailure(outcome.Failure),
	}}})
}

func (p *searchProgress) emit(event *pb.SearchResponse) {
	if p.err == nil {
		p.err = p.send(event)
	}
}

// Grab re-evaluates and submits the cached release, never a source supplied by the caller.
func (s *Service) Grab(ctx context.Context, req *pb.GrabRequest) (*pb.GrabResponse, error) {
	entry, busy := s.cache.acquire(req.GetHandle())
	if busy {
		return nil, rpcerror.New(connect.CodeUnavailable, "grab_release_pending", "This release is already being checked.", nil)
	}
	if entry == nil {
		return nil, staleHandle()
	}
	correction, err := decodeCorrection(entry, req)
	if err != nil {
		s.cache.finish(entry, false, nil)
		return nil, err
	}
	itemID, updated, err := s.domain.SubmitManual(ctx, entry.target, entry.release, acknowledged(entry.reasons, req.GetAcknowledgedReasons()), correction)
	if err == nil && updated != nil {
		// A re-evaluation of a corrected target is still a correction, never an implicit match.
		next := *updated
		next.Release = entry.release
		if correction != nil {
			next.MatchesTarget = false
		}
		handle := s.cache.finish(entry, false, &next)
		if handle == "" {
			return nil, staleHandle()
		}
		return &pb.GrabResponse{Result: &pb.GrabResponse_UpdatedOffer{UpdatedOffer: encodeOffer(handle, &next)}}, nil
	}
	ok := err == nil && itemID != ""
	s.cache.finish(entry, ok, nil)
	if !ok {
		return nil, rpcError(ctx, err, "Could not grab this release. Check the default download client and Issues.")
	}
	return &pb.GrabResponse{Result: &pb.GrabResponse_DownloadId{DownloadId: itemID}}, nil
}

func acknowledged(shown, received []string) []string {
	allowed := make(map[string]struct{}, len(shown))
	for _, reason := range shown {
		allowed[reason] = struct{}{}
	}
	var result []string
	for _, reason := range received {
		if _, ok := allowed[reason]; ok {
			result = append(result, reason)
			delete(allowed, reason)
		}
	}
	return result
}

func staleHandle() error {
	return rpcerror.New(connect.CodeNotFound, "grab_release_expired", "This release is no longer available from these results. Search again.", nil)
}

// Never send downstream errors or details: an indexer or client error can contain a source.
func rpcError(ctx context.Context, err error, fallback string) error {
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	switch {
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, "Request cancelled.")
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, "Request timed out.")
	case errors.Is(err, core.ErrSearchFailed):
		return rpcerror.New(connect.CodeUnavailable, "grab_search_unavailable", "No indexer completed the search. Try again or check your indexers in Settings.", nil)
	case errors.Is(err, core.ErrTarget):
		return rpcerror.New(connect.CodeFailedPrecondition, "grab_target_unavailable", "The library target is no longer available.", nil)
	case errors.Is(err, core.ErrCorrectionRequired):
		return rpcerror.New(connect.CodeAborted, "grab_match_changed", "Search again to confirm the current library match.", nil)
	case errors.Is(err, core.ErrUnavailable):
		return rpcerror.New(connect.CodeFailedPrecondition, "grab_destination_or_release_unavailable", "The download destination or release is unavailable. Check the default download client and Issues.", nil)
	default:
		return connect.NewError(connect.CodeInternal, fallback)
	}
}
