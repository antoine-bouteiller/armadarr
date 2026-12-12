package profiles

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/trash"
)

const syncName tasks.TaskName = "profiles.sync"

const reasonNamingKeyMissing tasks.IssueReason = "naming_key_missing"

// RegisterSync registers the daily sync before the manager runs. It requests an immediate run if
// the current index is missing, without changing the task manager's stored status.
func RegisterSync(ctx context.Context, manager *tasks.Manager, store *Store, download func(context.Context) (*trash.Guide, error)) (*tasks.Handle, error) {
	current, err := store.queries.HasCurrentGuide(ctx, indexFormat)
	if err != nil {
		return nil, fmt.Errorf("check TRaSH guide index version: %w", err)
	}
	handle := manager.Register(tasks.Job{
		Name: syncName, Schedule: "0 5 * * *",
		Backoff: func(failures int) time.Duration { return min(time.Hour<<min(failures-1, 5), 24*time.Hour) },
		Run: func(ctx context.Context, report *tasks.Report) error {
			guide, err := download(ctx)
			if err == nil && guide == nil {
				err = errors.New("guide download returned no data")
			}
			if err != nil {
				return &tasks.Failure{Reason: reasonGuideUnavailable, Subject: "guide", Message: err.Error(), Params: map[string]string{"error": err.Error()}}
			}
			store.syncGuide(ctx, report, guide)
			return nil
		},
	})
	if !valueOr(current, false) {
		handle.Request()
	}
	return handle, nil
}

func (s *Store) syncGuide(ctx context.Context, report *tasks.Report, guide *trash.Guide) {
	movie, series := indexKind(guide.Movie), indexKind(guide.Series)
	sharedErr := s.saveGuide(ctx, guide.Commit, movie, series)
	var selection Selection
	if sharedErr == nil {
		selection, sharedErr = s.GetSyncSettings(ctx)
	}
	for _, part := range []struct {
		kind  parser.MediaKind
		guide trash.Kind
		index KindIndex
		sel   KindSelection
	}{
		{parser.MediaMovie, guide.Movie, movie, selection.Movie},
		{parser.MediaSeries, guide.Series, series, selection.Series},
	} {
		scope := string(part.kind)
		if sharedErr != nil {
			reconcile(ctx, report, scope, []tasks.Issue{writeFailure(sharedErr)})
			continue
		}
		plan, blocked := planKind(part.kind, part.guide, part.index, part.sel)
		if len(blocked) > 0 {
			reconcile(ctx, report, scope, blocked)
			continue
		}
		if err := s.applyKind(ctx, part.kind, plan); err != nil {
			reconcile(ctx, report, scope, []tasks.Issue{writeFailure(err)})
			continue
		}
		for _, choice := range part.sel.MediaNaming.choices(part.kind) {
			if part.index.Naming[choice.slot][choice.key] == "" {
				plan.skipped = append(plan.skipped, tasks.Issue{
					Subject: choice.slot, Reason: reasonNamingKeyMissing,

					Params: map[string]string{"key": choice.key},
				})
			}
		}
		reconcile(ctx, report, scope, nil)
		reconcile(ctx, report, scope+"/skipped", uniqueIssues(plan.skipped))
	}
}

func writeFailure(err error) tasks.Issue {
	var inUse *ProfileInUse
	if errors.As(err, &inUse) {
		return tasks.Issue{Subject: inUse.TrashID, Reason: reasonProfileInUse, Params: map[string]string{"name": inUse.Name, "kind": string(inUse.MediaKind)}}
	}
	return tasks.Issue{Subject: "database", Reason: reasonWriteFailed, Params: map[string]string{"error": err.Error()}}
}

func reconcile(ctx context.Context, report *tasks.Report, scope string, issues []tasks.Issue) {
	if err := report.Reconcile(ctx, scope, issues); err != nil && ctx.Err() == nil {
		// Reporting failures must not turn a downloaded guide into a failed run or stop the
		// other media kind. The task manager owns the separate run scope and run history.
		slog.ErrorContext(ctx, "profile sync issues not recorded", "scope", scope, "error", err)
	}
}
