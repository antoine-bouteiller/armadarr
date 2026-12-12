package indexers

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/torznab"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
)

// GetTorznabCategories loads the feed's named movie and TV categories without recording a call.
func (s *Service) GetTorznabCategories(ctx context.Context, req *pb.GetTorznabCategoriesRequest) (*pb.GetTorznabCategoriesResponse, error) {
	rawURL := req.GetUrl()
	if _, err := indexerhttp.URL(rawURL); err != nil {
		return nil, rpcerror.New(connect.CodeInvalidArgument, "torznab_url_invalid", "invalid Torznab feed URL", nil)
	}
	apiKey := req.GetApiKey()
	if saved, ok := req.GetCredential().(*pb.GetTorznabCategoriesRequest_SavedIndexerId); ok {
		var err error
		apiKey, err = s.store.TorznabAPIKey(ctx, saved.SavedIndexerId, rawURL)
		if err != nil {
			return nil, rpcError(err, "could not read the saved Torznab feed", "torznab_saved_credentials_unavailable", "could not open saved Torznab credentials")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	client := s.clients.Direct
	if req.GetUseByparr() {
		client = s.clients.Solving
	}
	movies, series, err := torznab.Categories(ctx, client, rawURL, apiKey)
	if err != nil {
		return nil, categoryError(ctx, err)
	}
	result := &pb.GetTorznabCategoriesResponse{}
	for _, group := range []struct {
		categories []torznab.Category
		output     *[]*pb.TorznabCategory
	}{{movies, &result.Movies}, {series, &result.Series}} {
		for _, category := range group.categories {
			// Labels are supplied by the site, which could echo the request or its API key.
			if strings.Contains(category.Label, rawURL) ||
				(apiKey != "" && (strings.Contains(category.Label, apiKey) || strings.Contains(category.Label, url.QueryEscape(apiKey)))) {
				return nil, rpcerror.New(connect.CodeUnavailable, "torznab_categories_invalid", "Torznab feed returned invalid categories", nil)
			}
			*group.output = append(*group.output, &pb.TorznabCategory{Id: category.ID, Label: category.Label})
		}
	}
	return result, nil
}

func categoryError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return rpcError(ctx.Err(), "could not load Torznab categories", "torznab_categories_unavailable", "Torznab categories are unavailable")
	}
	var failure *indexerhttp.Error
	if errors.As(err, &failure) {
		switch failure.Failure {
		case indexerhttp.Unauthorized:
			return rpcerror.New(connect.CodeFailedPrecondition, "torznab_credentials_rejected", "Torznab feed rejected the credentials", nil)
		case indexerhttp.RateLimited:
			return rpcerror.New(connect.CodeResourceExhausted, "torznab_rate_limited", "Torznab feed is rate limiting requests", nil)
		case indexerhttp.Blocked:
			return rpcerror.New(connect.CodeUnavailable, "torznab_request_blocked", "Torznab feed blocked the request", nil)
		case indexerhttp.InvalidResponse:
			return rpcerror.New(connect.CodeUnavailable, "torznab_categories_invalid", "Torznab feed returned invalid categories", nil)
		}
	}
	return rpcerror.New(connect.CodeUnavailable, "torznab_categories_load_failed", "could not load Torznab categories", nil)
}
