package library

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

// EpisodeNumberConflict means a dropped TVDB episode still has a file at the incoming episode's number.
type EpisodeNumberConflict struct {
	SeasonNumber   int32
	EpisodeNumber  int32
	RetainedTVDBID int32
	IncomingTVDBID int32
}

func (e *EpisodeNumberConflict) subject() string {
	return fmt.Sprintf("S%02dE%02d", e.SeasonNumber, e.EpisodeNumber)
}

func (e *EpisodeNumberConflict) Error() string {
	return fmt.Sprintf("%s: retained TVDB episode %d has a file; TVDB episode %d now uses its number", e.subject(), e.RetainedTVDBID, e.IncomingTVDBID)
}

type refreshTitleID struct {
	kind MediaKind
	id   int32
}

func (title refreshTitleID) scope() string { return fmt.Sprintf("%s/%d", title.kind, title.id) }

type refreshState struct {
	tmdbID, tvdbID                     int
	refreshedAt                        *time.Time
	digital, physical                  *time.Time
	status                             SeriesStatus
	lastAiredAt                        *time.Time
	originalLanguage, metadataLanguage string
	languageOverride                   string
	missingOverviews                   bool
}

func (state refreshState) effectiveLanguage() string {
	if state.languageOverride != "" {
		return state.languageOverride
	}
	return state.originalLanguage
}

func (state refreshState) eligible(kind MediaKind, languages Languages, now time.Time) bool {
	const recent = 12 * time.Hour
	const stale = 30 * 24 * time.Hour
	if state.missingOverviews || state.refreshedAt == nil || state.metadataLanguage != languages.MetadataLanguage(state.effectiveLanguage()) {
		return true
	}
	age := now.Sub(*state.refreshedAt)
	switch {
	case age < recent:
		return false
	case age > stale:
		return true
	case kind == MediaMovie:
		release := earlierOf(state.digital, state.physical)
		return release == nil || now.Sub(*release) < stale
	default:
		return state.status != SeriesEnded || (state.lastAiredAt != nil && now.Sub(*state.lastAiredAt) < stale)
	}
}

const refreshTaskName tasks.TaskName = "library.refresh"

const refreshSchedule = "0 4 * * *"

// RefreshTitle refreshes a title now, ignoring scheduled eligibility. It clears stale issues on
// success but returns failures to the caller without reporting them to the background job.
func (l *Library) RefreshTitle(ctx context.Context, kind MediaKind, id int32) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	title := refreshTitleID{kind: kind, id: id}
	now := l.now()
	state, err := l.store.refreshState(ctx, title, now)
	if err != nil {
		return err
	}
	if err := l.updateMetadata(ctx, title, state, now); err != nil {
		return err
	}
	if l.refreshJob != nil {
		return l.refreshJob.Clear(ctx, title.scope())
	}
	return nil
}

func (l *Library) refresh(ctx context.Context, report *tasks.Report) error {
	titles, err := l.store.listRefreshTitles(ctx)
	if err != nil {
		return err
	}
	languages, err := l.Languages(ctx)
	if err != nil {
		return err
	}
	now := l.now()
	var failures []error
	for _, title := range titles {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := l.refreshScheduledTitle(ctx, report, title, languages, now); err != nil {
			failures = append(failures, fmt.Errorf("refresh %s: %w", title.scope(), err))
		}
	}
	return errors.Join(failures...)
}

func (l *Library) refreshScheduledTitle(ctx context.Context, report *tasks.Report, title refreshTitleID, languages Languages, now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	state, err := l.store.refreshState(ctx, title, now)
	if errors.Is(err, ErrNotFound) {
		return nil
	} // Removed since the job listed the IDs.
	if err != nil {
		return err
	}
	if !state.eligible(title.kind, languages, now) {
		return nil
	}
	err = l.updateMetadata(ctx, title, state, now)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var conflict *EpisodeNumberConflict
	var provider *MetadataError
	var issues []tasks.Issue
	switch {
	case err == nil:
	case errors.As(err, &conflict):
		issues = append(issues, tasks.Issue{Subject: conflict.subject(), Reason: "episode_number_conflict", Params: map[string]string{
			"retainedId": strconv.FormatInt(int64(conflict.RetainedTVDBID), 10), "incomingId": strconv.FormatInt(int64(conflict.IncomingTVDBID), 10),
		}})
	case errors.As(err, &provider):
		issues = append(issues, tasks.Issue{Subject: provider.Provider, Reason: provider.IssueReason(), Params: provider.issueParams()})
	default:
		return err
	}
	// Reconcile under the same lock so title/root removal cannot be followed by a stale issue.
	return report.Reconcile(ctx, title.scope(), issues)
}

func (l *Library) updateMetadata(ctx context.Context, title refreshTitleID, state refreshState, now time.Time) error {
	if title.kind == MediaMovie {
		movie, err := l.prepareMovie(ctx, state.tmdbID, state.effectiveLanguage(), state.languageOverride != "")
		if err != nil {
			return err
		}
		return l.store.refreshMovie(ctx, title.id, movie, now)
	}
	series, err := l.prepareSeries(ctx, state.tmdbID, state.tvdbID, state.effectiveLanguage(), state.languageOverride != "")
	if err != nil {
		return err
	}
	return l.store.refreshSeries(ctx, title.id, series, now)
}
