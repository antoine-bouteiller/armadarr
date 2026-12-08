// Package indexers serves the private indexer management RPCs.
package indexers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/durationpb"

	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

// Service serves the IndexerService RPCs.
type Service struct {
	indexers *core.Indexers
	store    *core.Store
	client   *http.Client
}

// New builds the service with the domain, its store and the direct HTTP client.
func New(indexers *core.Indexers, store *core.Store, client *http.Client) *Service {
	return &Service{indexers: indexers, store: store, client: client}
}

// Register mounts the indexer management service.
func (s *Service) Register(server *connect.Server) {
	armadarrv1connect.RegisterIndexerServiceHandler(server, s)
}

// ListIndexers lists all built-ins and saved Torznab feeds.
func (s *Service) ListIndexers(ctx context.Context, _ *pb.ListIndexersRequest) (*pb.ListIndexersResponse, error) {
	configs, err := s.indexers.List(ctx)
	if err != nil {
		return nil, rpcError(err, "could not list indexers", "indexers are unavailable")
	}
	result := &pb.ListIndexersResponse{Indexers: make([]*pb.Indexer, 0, len(configs))}
	for _, config := range configs {
		row, err := encodeIndexer(config)
		if err != nil {
			return nil, err
		}
		result.Indexers = append(result.Indexers, row)
	}
	return result, nil
}

// CreateTorznabIndexer saves a disabled Torznab feed.
func (s *Service) CreateTorznabIndexer(ctx context.Context, req *pb.CreateTorznabIndexerRequest) (*pb.CreateTorznabIndexerResponse, error) {
	if req.GetSettings() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "Torznab settings are required")
	}
	_, settings, err := marshalSettings(core.Torznab, req.GetSettings())
	if err != nil {
		return nil, err
	}
	config, err := s.indexers.Create(ctx, core.Change{
		Name: new(req.GetName()), Settings: settings, APIKey: req.ApiKey, LastResort: req.LastResort, RSS: req.Rss,
	})
	if err != nil {
		return nil, rpcError(err, "could not create Torznab indexer", "Torznab indexer cannot be created")
	}
	row, err := encodeIndexer(config)
	if err != nil {
		return nil, err
	}
	return &pb.CreateTorznabIndexerResponse{Indexer: row}, nil
}

// UpdateIndexer applies only the fields supplied by the caller.
func (s *Service) UpdateIndexer(ctx context.Context, req *pb.UpdateIndexerRequest) (*pb.UpdateIndexerResponse, error) {
	change := core.Change{Name: req.Name, Enabled: req.Enabled, LastResort: req.LastResort, RSS: req.Rss}
	if settings := req.GetSettings(); settings != nil {
		kind, raw, err := decodeSettings(settings)
		if err != nil {
			return nil, err
		}
		// An immutable kind check is necessary even for identical settings shapes.
		stored, err := s.store.Get(ctx, req.GetId())
		if err != nil {
			return nil, rpcError(err, "could not read indexer", "indexer is unavailable")
		}
		if stored.Kind != kind {
			return nil, connect.NewError(connect.CodeInvalidArgument, "settings do not match indexer kind")
		}
		change.Settings = raw
	}
	switch credential := req.GetCredentialChange().(type) {
	case *pb.UpdateIndexerRequest_Passkey:
		change.Passkey = &credential.Passkey
	case *pb.UpdateIndexerRequest_ClearPasskey:
		change.ClearPasskey = true
	case *pb.UpdateIndexerRequest_ApiKey:
		change.APIKey = &credential.ApiKey
	case *pb.UpdateIndexerRequest_ClearApiKey:
		change.ClearAPIKey = true
	}
	config, err := s.indexers.Update(ctx, req.GetId(), change)
	if err != nil {
		return nil, rpcError(err, "could not update indexer", "YggReborn requires a passkey")
	}
	row, err := encodeIndexer(config)
	if err != nil {
		return nil, err
	}
	return &pb.UpdateIndexerResponse{Indexer: row}, nil
}

// DeleteTorznabIndexer removes a saved Torznab feed and its call history.
func (s *Service) DeleteTorznabIndexer(ctx context.Context, req *pb.DeleteTorznabIndexerRequest) (*pb.DeleteTorznabIndexerResponse, error) {
	if err := s.indexers.Delete(ctx, req.GetId()); err != nil {
		return nil, rpcError(err, "could not delete Torznab indexer", "built-in indexers cannot be deleted")
	}
	return &pb.DeleteTorznabIndexerResponse{}, nil
}

// TestIndexer reports the site's outcome without exposing its underlying error or releases.
func (s *Service) TestIndexer(ctx context.Context, req *pb.TestIndexerRequest) (*pb.TestIndexerResponse, error) {
	outcome, err := s.indexers.Test(ctx, req.GetId())
	if err != nil {
		return nil, rpcError(err, "could not test indexer", "YggReborn requires a passkey")
	}
	return &pb.TestIndexerResponse{Failure: encodeFailure(outcome.Failure), Elapsed: durationpb.New(outcome.Elapsed)}, nil
}

// GetIndexerStats returns statistics across indexers for the selected rolling period.
func (s *Service) GetIndexerStats(ctx context.Context, req *pb.GetIndexerStatsRequest) (*pb.GetIndexerStatsResponse, error) {
	days := req.GetDays()
	switch days {
	case 1, 7, 30, 90:
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, "days must be 1, 7, 30 or 90")
	}
	stats, err := s.indexers.Stats(ctx, time.Now().Add(-time.Duration(days)*24*time.Hour))
	if err != nil {
		return nil, rpcError(err, "could not read indexer statistics", "indexer statistics are unavailable")
	}
	result := &pb.GetIndexerStatsResponse{Stats: make([]*pb.IndexerStats, 0, len(stats))}
	for _, row := range stats {
		result.Stats = append(result.Stats, &pb.IndexerStats{
			IndexerId: row.IndexerID, Queries: row.Queries, RssQueries: row.RSSQueries, Grabs: row.Grabs,
			Failures: row.Failures, MeanResponse: durationpb.New(row.MeanResponse),
		})
	}
	return result, nil
}

func encodeFailure(failure core.Failure) pb.IndexerFailure {
	switch failure {
	case "":
		return pb.IndexerFailure_INDEXER_FAILURE_UNSPECIFIED
	case core.Unreachable:
		return pb.IndexerFailure_INDEXER_FAILURE_UNREACHABLE
	case core.Unauthorized:
		return pb.IndexerFailure_INDEXER_FAILURE_UNAUTHORIZED
	case core.RateLimited:
		return pb.IndexerFailure_INDEXER_FAILURE_RATE_LIMITED
	case core.Blocked:
		return pb.IndexerFailure_INDEXER_FAILURE_BLOCKED
	default:
		return pb.IndexerFailure_INDEXER_FAILURE_INVALID_RESPONSE
	}
}

// Domain errors can wrap opaque database and site errors; use only fixed response messages.
func rpcError(err error, fallback, precondition string) error {
	switch {
	case errors.Is(err, core.ErrNameTaken):
		return connect.NewError(connect.CodeAlreadyExists, "indexer name is already in use")
	case errors.Is(err, core.ErrInvalid):
		return connect.NewError(connect.CodeInvalidArgument, "invalid indexer configuration")
	case errors.Is(err, core.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, "indexer not found")
	case errors.Is(err, core.ErrPrecondition):
		return connect.NewError(connect.CodeFailedPrecondition, precondition)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, "indexer request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, "indexer request timed out")
	default:
		return connect.NewError(connect.CodeInternal, fallback)
	}
}
