package subtitles

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/check"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/providers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

// Service coordinates subtitle searches and operator actions on the shared catalog.
type Service struct {
	pool      *pgxpool.Pool
	catalog   *library.Library
	providers *providers.Providers
	settings  *settings.TranslationStore
	client    *http.Client
	detector  check.VAD
	issues    *tasks.Store
	now       func() time.Time
	searches  sync.Map // media ID -> channel closed when the active search finishes
}

// New builds the subtitle domain on the library's database and publication journal.
// A nil translation client leaves configured engines unavailable, not disabled.
func New(pool *pgxpool.Pool, catalog *library.Library, accounts *providers.Providers, store *settings.TranslationStore, client *http.Client, detector check.VAD) *Service {
	return &Service{
		pool: pool, catalog: catalog, providers: accounts, settings: store,
		client: client, detector: detector, issues: tasks.NewStore(pool), now: time.Now,
	}
}

// RegisterJobs registers daily subtitle search in server local time.
func (s *Service) RegisterJobs(manager *tasks.Manager) {
	manager.Register(tasks.Job{Name: "subtitles.search", Schedule: "0 5 * * *", Run: s.run})
}

func (s *Service) run(ctx context.Context, _ *tasks.Report) error {
	if err := s.providers.Prune(ctx); err != nil {
		return err
	}
	if err := s.clearOrphans(ctx); err != nil {
		return err
	}
	rows, err := s.pool.Query(ctx, `SELECT 'movie' AS kind,id FROM movies UNION ALL SELECT 'series',id FROM series ORDER BY kind,id`)
	if err != nil {
		return err
	}
	titles, err := pgx.CollectRows(rows, pgx.RowToStructByPos[titleID])
	if err != nil {
		return err
	}
	run := s.translationRun(ctx)
	for _, id := range titles {
		if err := ctx.Err(); err != nil {
			return err
		}
		var state titleState
		err := s.catalog.WithSubtitleLock(ctx, func() error {
			var err error
			state, err = s.title(ctx, id)
			if err != nil {
				return err
			}
			return s.reconcile(ctx, state, issueChange{})
		})
		if err != nil {
			if !errors.Is(err, library.ErrNotFound) {
				slog.WarnContext(ctx, "reconcile subtitles", "scope", id.scope(), "error", err)
			}
			continue
		}
		refresh := false
		for _, item := range state.videos {
			if len(item.missing) == 0 {
				continue
			}
			installed, err := s.search(ctx, item.file.ID, run)
			if err == nil && len(installed) == 0 {
				refresh = true
			} else if err != nil && !errors.Is(err, library.ErrNotFound) {
				slog.WarnContext(ctx, "search subtitles", "media_file_id", item.file.ID, "error", err)
			}
		}
		// A scan may satisfy a want during search. Reconcile misses once per title.
		if refresh {
			err := s.catalog.WithSubtitleLock(ctx, func() error { return s.refresh(ctx, id, issueChange{}) })
			if err != nil && !errors.Is(err, library.ErrNotFound) {
				slog.WarnContext(ctx, "reconcile subtitles", "scope", id.scope(), "error", err)
			}
		}
	}
	return ctx.Err()
}
