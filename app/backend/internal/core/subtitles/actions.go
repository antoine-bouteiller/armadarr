package subtitles

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

// Review resolves an inconclusive verdict only for the exact displayed generation.
func (s *Service) Review(ctx context.Context, id int32, generation library.FileIdentity, accept bool) error {
	return s.catalog.WithSubtitleLock(ctx, func() error {
		observed, file, sub, err := s.forSidecar(ctx, id)
		if err != nil {
			return err
		}
		defer file.Close()
		if sub.Verdict != "inconclusive" {
			return errStale
		}
		if err := observed.confirm(sub, generation); err != nil {
			return err
		}
		sub.Verdict = "passed"
		if !accept {
			sub.Verdict = "invalid"
		}
		return s.saveVerdict(ctx, observed, sub, generation, "rejected")
	})
}

func (s *Service) saveVerdict(ctx context.Context, observed observation, sub library.SubtitleFile, generation library.FileIdentity, reason string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	err := pgx.BeginFunc(ctx, s.pool, func(txn pgx.Tx) error {
		return observed.verdict(ctx, s.queries.WithTx(txn), sub, generation, reason)
	})
	if err != nil {
		return err
	}
	s.refreshCommitted(context.WithoutCancel(ctx), observed.titleID, issueChange{sidecar: sub.Path, reason: reason, generation: &generation})
	return nil
}

// refreshCommitted runs under the catalog lock with cancellation detached. A refresh
// failure does not undo the confirmed mutation; the scheduled run can reconcile it again.
func (s *Service) refreshCommitted(ctx context.Context, id titleID, change issueChange) {
	if err := s.refresh(ctx, id, change); err != nil {
		slog.WarnContext(ctx, "reconcile subtitles after commit", "scope", id.scope(), "error", err)
	}
}

func (s *Service) refresh(ctx context.Context, id titleID, change issueChange) error {
	state, err := s.title(ctx, id)
	if err != nil {
		return err
	}
	return s.reconcile(ctx, state, change)
}
