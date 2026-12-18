package providers

import (
	"context"
	"time"
)

// WindowStats aggregates recorded logical calls over a rolling number of days.
type WindowStats struct {
	Days                                                                            int
	Calls, AutomaticSearches, InteractiveSearches, Downloads, Auth, Tests, Failures int64
}

// Stats includes the 1-, 7-, 30- and 90-day windows for one configured account.
type Stats struct {
	ProviderID int32
	Windows    []WindowStats
}

const retention = 90 * 24 * time.Hour

// Stats returns the four rolling call windows for every saved account, including empty windows.
func (p *Providers) Stats(ctx context.Context) ([]Stats, error) {
	rows, err := p.store.queries.AccountStats(ctx, p.now())
	if err != nil {
		return nil, storageError(ctx, "read account statistics", err)
	}
	var stats []Stats
	for _, row := range rows {
		if len(stats) == 0 || stats[len(stats)-1].ProviderID != row.ProviderID {
			stats = append(stats, Stats{ProviderID: row.ProviderID})
		}
		stats[len(stats)-1].Windows = append(stats[len(stats)-1].Windows, WindowStats{
			Days: int(row.Days), Calls: row.Calls, AutomaticSearches: row.AutomaticSearches, InteractiveSearches: row.InteractiveSearches,
			Downloads: row.Downloads, Auth: row.Auth, Tests: row.Tests, Failures: row.Failures,
		})
	}
	return stats, nil
}

// Prune removes only call records older than 90 days. The daily job calls it.
func (p *Providers) Prune(ctx context.Context) error {
	err := p.store.queries.PruneCalls(ctx, p.now().Add(-retention))
	return storageError(ctx, "prune call records", err)
}
