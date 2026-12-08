package indexers

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/internal/sqlc"
)

// Stats summarizes an indexer's recorded calls in the requested period.
type Stats struct {
	IndexerID                            int32
	Queries, RSSQueries, Grabs, Failures int64
	MeanResponse                         time.Duration
}

// Record persists a call without a URL. Only searches carry query terms.
func (s *Store) Record(ctx context.Context, id int32, kind, query string, failure Failure, elapsed *time.Duration, count *int) error {
	callKind := sqlc.IndexerCallKind(kind)
	call := sqlc.RecordIndexerCallParams{IndexerID: id, Kind: callKind}
	if callKind == sqlc.IndexerCallKindAutomaticSearch || callKind == sqlc.IndexerCallKindInteractiveSearch {
		call.Query = query
	}
	if failure != "" {
		value := sqlc.IndexerCallFailure(failure)
		call.Failure = &value
	}
	if elapsed != nil {
		ms := elapsed.Milliseconds()
		if *elapsed < 0 || ms > math.MaxInt32 {
			return fmt.Errorf("%w: call duration is out of range", ErrInvalid)
		}
		value := int32(ms) //nolint:gosec // The duration and millisecond range are checked above.
		call.ElapsedMs = &value
	}
	if count != nil {
		if *count < 0 || *count > math.MaxInt32 {
			return fmt.Errorf("%w: call result count is out of range", ErrInvalid)
		}
		value := int32(*count)
		call.ResultCount = &value
	}
	return storeError("record indexer call", s.q.RecordIndexerCall(ctx, call))
}

const callRetentionDays = 90

// Stats includes indexers with no calls. Failed calls and untimed grabs do not affect the mean.
func (s *Store) Stats(ctx context.Context, since time.Time) ([]Stats, error) {
	rows, err := s.q.GetIndexerStats(ctx, sqlc.GetIndexerStatsParams{Since: since, RetentionDays: callRetentionDays})
	if err != nil {
		return nil, storeError("read indexer statistics", err)
	}
	stats := make([]Stats, 0, len(rows))
	for _, row := range rows {
		stats = append(stats, Stats{
			IndexerID: row.ID, Queries: row.Queries, RSSQueries: row.RssQueries, Grabs: row.Grabs, Failures: row.Failures,
			MeanResponse: time.Duration(math.Round(row.MeanMs * float64(time.Millisecond))),
		})
	}
	return stats, nil
}

// Prune removes call records older than the retention period.
func (s *Store) Prune(ctx context.Context) error {
	return storeError("prune indexer calls", s.q.PruneIndexerCalls(ctx, callRetentionDays))
}
