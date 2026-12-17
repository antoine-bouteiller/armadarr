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
	now := p.now()
	rows, err := p.store.pool.Query(ctx, `SELECT a.id, w.days, count(c.id),
			count(c.id) FILTER (WHERE c.kind = 'automatic_search'),
			count(c.id) FILTER (WHERE c.kind = 'interactive_search'),
			count(c.id) FILTER (WHERE c.kind = 'download'),
			count(c.id) FILTER (WHERE c.kind = 'auth'),
			count(c.id) FILTER (WHERE c.kind = 'test'),
			count(c.failure)
		FROM subtitle_providers a CROSS JOIN (VALUES (1), (7), (30), (90)) AS w(days)
		LEFT JOIN subtitle_provider_calls c ON c.subtitle_provider_id = a.id
			AND c.occurred_at BETWEEN $1::timestamptz - w.days * interval '24 hours' AND $1
		GROUP BY a.id, w.days ORDER BY a.id, w.days`, now)
	if err != nil {
		return nil, storageError(ctx, "read account statistics", err)
	}
	defer rows.Close()
	var stats []Stats
	for rows.Next() {
		var id int32
		var window WindowStats
		if err := rows.Scan(&id, &window.Days, &window.Calls, &window.AutomaticSearches, &window.InteractiveSearches,
			&window.Downloads, &window.Auth, &window.Tests, &window.Failures); err != nil {
			return nil, storageError(ctx, "read account statistics", err)
		}
		if len(stats) == 0 || stats[len(stats)-1].ProviderID != id {
			stats = append(stats, Stats{ProviderID: id})
		}
		stats[len(stats)-1].Windows = append(stats[len(stats)-1].Windows, window)
	}
	return stats, storageError(ctx, "read account statistics", rows.Err())
}

// Prune removes only call records older than 90 days. The daily job calls it.
func (p *Providers) Prune(ctx context.Context) error {
	_, err := p.store.pool.Exec(ctx, `DELETE FROM subtitle_provider_calls WHERE occurred_at < $1`, p.now().Add(-retention))
	return storageError(ctx, "prune call records", err)
}
