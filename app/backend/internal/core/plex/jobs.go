package plex

import (
	"context"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

// RegisterJobs schedules pending work and a separate read-only check for metadata drift.
func (d *Domain) RegisterJobs(manager *tasks.Manager, catalog *library.Library) {
	manager.Register(tasks.Job{
		Name: "plex.sync", Schedule: "*/15 * * * *", Backoff: syncBackoff,
		Run: func(ctx context.Context, _ *tasks.Report) error { return d.sync(ctx, catalog) },
	})
	manager.Register(tasks.Job{
		Name: "plex.verify", Schedule: "0 2 * * *",
		Run: func(ctx context.Context, _ *tasks.Report) error { return d.verify(ctx, catalog) },
	})
}

func syncBackoff(failures int) time.Duration {
	if failures >= 5 {
		return time.Hour
	}
	return 5 * time.Minute << (failures - 1)
}
