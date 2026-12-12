// Package indexerwire maps indexer outcomes to the shared Connect enum.
package indexerwire

import (
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
)

// EncodeFailure maps a site failure; an empty failure is UNSPECIFIED.
func EncodeFailure(failure indexers.Failure) pb.IndexerFailure {
	switch failure {
	case "":
		return pb.IndexerFailure_INDEXER_FAILURE_UNSPECIFIED
	case indexers.Unreachable:
		return pb.IndexerFailure_INDEXER_FAILURE_UNREACHABLE
	case indexers.Unauthorized:
		return pb.IndexerFailure_INDEXER_FAILURE_UNAUTHORIZED
	case indexers.RateLimited:
		return pb.IndexerFailure_INDEXER_FAILURE_RATE_LIMITED
	case indexers.Blocked:
		return pb.IndexerFailure_INDEXER_FAILURE_BLOCKED
	default:
		return pb.IndexerFailure_INDEXER_FAILURE_INVALID_RESPONSE
	}
}
