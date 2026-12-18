package subtitles

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/check"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/providers"
)

// Search uses the same per-video admission and ranking as the job, without fallback.
func (s *Service) Search(ctx context.Context, mediaID int32) ([]library.SubtitleFile, error) {
	return s.search(ctx, mediaID, nil)
}

func (s *Service) search(ctx context.Context, mediaID int32, run *translationRun) ([]library.SubtitleFile, error) {
	done := make(chan struct{})
	for {
		other, loaded := s.searches.LoadOrStore(mediaID, done)
		if !loaded {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-other.(chan struct{}):
		}
	}
	defer close(done)
	defer s.searches.Delete(mediaID)
	var before observation
	var file *os.File
	err := s.catalog.WithSubtitleLock(ctx, func() error {
		owner, _, err := s.owner(ctx, mediaID, 0)
		if err != nil {
			return err
		}
		filter := mediaID
		if run == nil {
			filter = 0
		}
		state, err := s.readTitle(ctx, owner, filter)
		if err != nil {
			return err
		}
		if run == nil {
			if err := s.reconcile(ctx, state, issueChange{}); err != nil {
				return err
			}
		}
		item, ok := state.find(mediaID)
		if !ok || len(item.missing) == 0 {
			return nil
		}
		before, file, err = s.observe(ctx, state, item)
		return err
	})
	if err != nil || file == nil {
		return nil, err
	}
	defer file.Close()
	batch := before.timing(file)
	var installed []library.SubtitleFile
	for _, want := range before.missing {
		choice, err := s.choose(ctx, before, &batch, want, run == nil)
		if err != nil {
			return installed, err
		}
		if choice == nil && run != nil && !want.Forced {
			choice, err = s.fallback(ctx, before, want, run)
			if err != nil {
				return installed, err
			}
		}
		if choice == nil {
			continue
		}
		row, err := s.install(ctx, before, want, *choice)
		if err != nil {
			return installed, err
		}
		installed = append(installed, row)
	}
	if run == nil && len(installed) == 0 {
		// A scan can satisfy the want while providers are being queried.
		err = s.catalog.WithSubtitleLock(ctx, func() error { return s.refresh(ctx, before.titleID, issueChange{}) })
	}
	return installed, err
}

type choice struct {
	result      check.Result
	candidate   providers.Candidate
	translation *translation
}

func (s *Service) choose(ctx context.Context, before observation, batch *timing, want Want, interactive bool) (*choice, error) {
	query := before.query
	query.Interactive, query.Language, query.Forced = interactive, want.Language, want.Forced
	hash, err := s.providers.WantsMovieHash(ctx, query)
	if err != nil {
		return nil, err
	}
	if hash {
		query.MovieHash = providers.MovieHash(batch.video.File, before.identity.SizeBytes)
	}
	ranked, err := s.providers.Candidates(ctx, query)
	if err != nil {
		return nil, err
	}
	var kept *choice
	attempts := 0
	for _, candidate := range ranked {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if attempts == 3 {
			break
		}
		body, attempted, err := s.providers.Download(ctx, candidate)
		if attempted {
			attempts++
		}
		var failure *providers.Error
		if err != nil && !errors.As(err, &failure) {
			return nil, err
		}
		if err != nil || !attempted {
			continue
		}
		if !want.Forced {
			body = StripHearingImpaired(body)
		}
		result, err := batch.judge(ctx, check.Subtitle{SRT: body, Forced: want.Forced}, s.detector)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			slog.WarnContext(ctx, "subtitle check failed; keeping unverified download without verdict", "media_file_id", before.file.ID, "error", err)
			return &choice{result: check.Result{SRT: body}, candidate: candidate}, nil
		}
		switch result.Verdict {
		case check.Invalid:
			if err := s.rejectDownload(ctx, before, want, candidate, result.Reason); err != nil {
				return nil, err
			}
		case check.Inconclusive:
			if kept == nil {
				kept = &choice{result: result, candidate: candidate}
			}
		case check.Passed:
			return &choice{result: result, candidate: candidate}, nil
		}
	}
	return kept, ctx.Err()
}

func (s *Service) rejectDownload(ctx context.Context, before observation, want Want, candidate providers.Candidate, reason string) error {
	return s.catalog.WithSubtitleLock(ctx, func() error {
		current, err := s.current(ctx, before, false)
		if err != nil {
			return err
		}
		if !slices.Contains(current.missing, want) {
			return errStale
		}
		err = pgx.BeginFunc(ctx, s.pool, func(txn pgx.Tx) error {
			return current.block(ctx, s.queries.WithTx(txn), candidate.ReleaseName, historyData{Language: want.Language, Provider: string(candidate.Kind), Upstream: candidate.ID, Reason: reason})
		})
		if err != nil {
			return err
		}
		return s.refresh(ctx, current.titleID, issueChange{})
	})
}
