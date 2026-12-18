package subtitles

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/check"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/translate"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
)

// One immutable configuration snapshot and one chain (including rate limits) per job.
type translationRun struct {
	chain    *translate.Chain
	disabled bool
	attempts int
}

func (s *Service) translationRun(ctx context.Context) *translationRun {
	run := &translationRun{}
	cfg, err := s.settings.Load(ctx)
	if err == nil {
		run.disabled = cfg.Gemini.Priority == 0 && cfg.GoogleWebPriority == 0
		if !run.disabled && s.client != nil {
			run.chain, err = translate.NewChain(translate.ConfigFromSettings(cfg), s.client)
		}
	}
	if err != nil {
		slog.WarnContext(ctx, "subtitle translation settings unavailable", "error", err)
	}
	return run
}

type translation struct {
	issue    tasks.StoredIssue
	source   track
	stripped []byte
}

func (o observation) selectSource(target string) (track, []byte) {
	var rows []library.SubtitleFile
	for _, row := range o.file.Subtitles {
		if row.Language != target && !row.Forced && row.Format == "subrip" && (row.Verdict == "passed" || row.Verdict == "") {
			rows = append(rows, row)
		}
	}
	slices.SortFunc(rows, func(first, second library.SubtitleFile) int {
		if first.Verdict != second.Verdict {
			return cmp.Compare(second.Verdict, first.Verdict)
		}
		if first.Language != second.Language {
			if first.Language == o.title.OriginalLanguage {
				return -1
			}
			if second.Language == o.title.OriginalLanguage {
				return 1
			}
		}
		if first.Origin != second.Origin {
			if first.Origin == "translated" {
				return 1
			}
			if second.Origin == "translated" {
				return -1
			}
		}
		return cmp.Or(cmp.Compare(len(first.Path), len(second.Path)), cmp.Compare(first.Path, second.Path))
	})
	for _, row := range rows {
		input, err := o.readTrack(row)
		if err != nil {
			continue
		}
		stripped := StripHearingImpaired(input.raw)
		if cues, err := transcoding.ParseSRT(stripped); err == nil && len(cues) > 0 {
			return input, stripped
		}
	}
	return track{}, nil
}

func (s *Service) due(ctx context.Context, current observation, want Want) (tasks.StoredIssue, bool, error) {
	var issue tasks.StoredIssue
	if !slices.Contains(current.missing, want) {
		return issue, false, nil
	}
	err := s.pool.QueryRow(ctx, `SELECT id, first_seen_at FROM issues
 WHERE source='subtitles.search' AND scope=$1 AND subject=$2 AND reason='missing_subtitle'
 AND params->>'language'=$3 AND params->>'media_file_id'=$4 AND params->>'alert'='false'`,
		current.scope(), sidecarPath(current.file.Path, want), want.Language, decimal(current.file.ID)).Scan(&issue.ID, &issue.FirstSeenAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return issue, false, nil
	}
	return issue, err == nil && !s.now().Before(issue.FirstSeenAt.Add(72*time.Hour)), err
}

func (s *Service) translated(ctx context.Context, id int32, language string) (bool, error) {
	var success bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM history WHERE event='subtitle_translated' AND data::jsonb @> jsonb_build_object('media_file_id',$1::int,'language',$2::text))`, id, language).Scan(&success)
	return success, err
}

func (s *Service) fallback(ctx context.Context, before observation, want Want, run *translationRun) (*choice, error) {
	var attempt translation
	err := s.catalog.WithSubtitleLock(ctx, func() error {
		current, err := s.current(ctx, before, false)
		if err != nil {
			return err
		}
		issue, eligible, err := s.due(ctx, current, want)
		if err != nil || !eligible {
			return err
		}
		success, err := s.translated(ctx, current.file.ID, want.Language)
		if err != nil {
			return err
		}
		attempt.issue = issue
		if !success && !run.disabled {
			attempt.source, attempt.stripped = current.selectSource(want.Language)
		}
		return nil
	})
	if err != nil || attempt.issue.ID == 0 {
		return nil, err
	}
	if attempt.stripped == nil || run.disabled {
		return nil, s.enableAlert(ctx, before, want, attempt.issue, run.disabled)
	}
	if run.chain == nil || run.attempts >= 3 {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	run.attempts++
	body, err := translate.File(ctx, run.chain, attempt.stripped, attempt.source.row.Language, want.Language)
	if err != nil {
		return nil, err
	}
	return &choice{result: check.Result{SRT: body}, translation: &attempt}, nil
}

func (s *Service) recheckDue(ctx context.Context, current observation, want Want, original tasks.StoredIssue) (bool, error) {
	issue, eligible, err := s.due(ctx, current, want)
	if err != nil {
		return false, err
	}
	if !eligible || issue.ID != original.ID || !issue.FirstSeenAt.Equal(original.FirstSeenAt) {
		return false, errStale
	}
	return s.translated(ctx, current.file.ID, want.Language)
}

func (s *Service) enableAlert(ctx context.Context, before observation, want Want, issue tasks.StoredIssue, disabled bool) error {
	return s.catalog.WithSubtitleLock(ctx, func() error {
		current, err := s.current(ctx, before, false)
		if err != nil {
			return err
		}
		success, err := s.recheckDue(ctx, current, want, issue)
		if err != nil {
			return err
		}
		if !success && !disabled {
			if _, source := current.selectSource(want.Language); source != nil {
				return errStale
			}
		}
		// Only this issue changed. The job reconciles both full scopes after the title.
		_, err = s.pool.Exec(ctx, `UPDATE issues SET params=jsonb_set(params, '{alert}', '"true"')
 WHERE id=$1 AND first_seen_at=$2 AND params->>'language'=$3 AND params->>'media_file_id'=$4 AND params->>'alert'='false'`,
			issue.ID, issue.FirstSeenAt, want.Language, decimal(current.file.ID))
		return err
	})
}

func (s *Service) recheckTranslation(ctx context.Context, current observation, want Want, attempt *translation) error {
	success, err := s.recheckDue(ctx, current, want, attempt.issue)
	if err != nil {
		return err
	}
	if success {
		return errStale
	}
	return attempt.source.unchanged(current)
}
