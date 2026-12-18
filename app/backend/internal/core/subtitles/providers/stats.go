package providers

import (
	"context"
	"math"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/providers/internal/sqlc"
)

// Stats summarizes an account's recorded calls in the requested period.
type Stats struct {
	ProviderID                    int32
	Searches, Downloads, Failures int64
	MeanResponse                  time.Duration
}

const retention = 90 * 24 * time.Hour

// Stats includes accounts with no calls. Only successful calls affect the mean.
func (p *Providers) Stats(ctx context.Context, since time.Time) ([]Stats, error) {
	now := p.now()
	rows, err := p.store.queries.GetProviderStats(ctx, sqlc.GetProviderStatsParams{Since: since, Cutoff: now.Add(-retention), AsOf: now})
	if err != nil {
		return nil, storageError(ctx, "read account statistics", err)
	}
	stats := make([]Stats, 0, len(rows))
	for _, row := range rows {
		stats = append(stats, Stats{
			ProviderID: row.ProviderID, Searches: row.Searches, Downloads: row.Downloads, Failures: row.Failures,
			MeanResponse: time.Duration(math.Round(row.MeanMs * float64(time.Millisecond))),
		})
	}
	return stats, nil
}

// Prune removes only call records older than 90 days. The daily job calls it.
func (p *Providers) Prune(ctx context.Context) error {
	err := p.store.queries.PruneCalls(ctx, p.now().Add(-retention))
	return storageError(ctx, "prune call records", err)
}
