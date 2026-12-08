package indexers_test

import (
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
)

func TestGetIndexerStatsSeparatesPeriodsAndCallKinds(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := dbtest.New(t)
	api := privateIndexerClient(t, newIndexerService(t, db, http.DefaultClient))
	id := findIndexer(t, api, "Knaben").GetId()
	pool, err := database.Open(ctx, db)
	requireSuccess(t, err)
	defer pool.Close()
	_, err = pool.Exec(ctx, `INSERT INTO indexer_calls (indexer_id, occurred_at, kind, query, failure, elapsed_ms) VALUES
		($1, now() - interval '12 hours', 'automatic_search', '', NULL, 100),
		($1, now() - interval '1 day', 'grab', '', NULL, NULL),
		($1, now() - interval '10 days', 'interactive_search', '', NULL, 300),
		($1, now() - interval '10 days', 'rss', '', 'unreachable', 900),
		($1, now() - interval '10 days', 'grab', '', NULL, 500),
		($1, now() - interval '91 days', 'automatic_search', '', NULL, 700)`, id)
	requireSuccess(t, err)

	for _, tc := range []struct {
		days                        int32
		queries, rss, grabs, failed int64
		mean                        time.Duration
	}{
		{1, 1, 0, 0, 0, 100 * time.Millisecond},
		{7, 1, 0, 1, 0, 100 * time.Millisecond},
		{30, 2, 1, 2, 1, 300 * time.Millisecond},
		{90, 2, 1, 2, 1, 300 * time.Millisecond},
	} {
		response, err := api.GetIndexerStats(ctx, &pb.GetIndexerStatsRequest{Days: tc.days})
		requireSuccess(t, err)
		var stats *pb.IndexerStats
		for _, row := range response.GetStats() {
			if row.GetIndexerId() == id {
				stats = row
			}
		}
		if stats == nil || stats.GetQueries() != tc.queries || stats.GetRssQueries() != tc.rss || stats.GetGrabs() != tc.grabs ||
			stats.GetFailures() != tc.failed || stats.GetMeanResponse().AsDuration() != tc.mean {
			t.Errorf("stats for %d days = %v; want queries=%d RSS=%d grabs=%d failures=%d mean=%v", tc.days, stats, tc.queries, tc.rss, tc.grabs, tc.failed, tc.mean)
		}
	}
	_, err = api.GetIndexerStats(ctx, &pb.GetIndexerStatsRequest{Days: 91})
	requireCode(t, err, connect.CodeInvalidArgument)
}
