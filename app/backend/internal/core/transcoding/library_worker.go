package transcoding

import (
	"context"
	"errors"
	"log/slog"
	"os"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

// NewLibraryJob uses the same process-wide FIFO worker and preparer as imports.
func NewLibraryJob(catalog *library.Library, issues *tasks.Store, worker *Worker, preparer *Preparer) *LibraryJob {
	return &LibraryJob{catalog: catalog, issues: issues, worker: worker, preparer: preparer}
}

func (s *LibraryJob) enqueue(candidate library.TranscodeFile) error {
	key := Key{Source: "library/" + fileScope(candidate.ID), Identity: candidate.Identity, Original: candidate.Original, Languages: candidate.Languages}
	var publication *library.Publication
	_, err := s.worker.Submit(key, Job{
		Open: func(ctx context.Context) (*os.File, error) {
			return s.catalog.OpenTranscodeSource(ctx, candidate)
		},
		Prepare: func(ctx context.Context, src *os.File) (Prepared, error) {
			var err error
			publication, err = s.catalog.BeginPublication(ctx, candidate.RootID, candidate.TitleDir())
			if err != nil {
				return Prepared{}, err
			}
			result, err := s.preparer.PrepareFile(ctx, src, candidate.Original, candidate.Languages, publication.Stage())
			if err != nil {
				return Prepared{}, errors.Join(err, publication.Discard(context.WithoutCancel(ctx)))
			}
			return result, nil
		},
		Publish: func(ctx context.Context, _ *os.File, result Prepared) error {
			if result.StagedMP4 == "" {
				err := s.catalog.SaveUnchangedTranscode(ctx, candidate, result.Snapshot)
				return errors.Join(err, publication.Discard(context.WithoutCancel(ctx)))
			}
			var sidecars []string
			for _, s := range result.Sidecars {
				sidecars = append(sidecars, s.Path)
			}
			return publication.FinishTranscode(ctx, candidate, result.StagedMP4, result.Snapshot, sidecars)
		},
		OnOutcome: func(ctx context.Context, outcome error) error {
			err := s.catalog.WithTranscodeRow(ctx, candidate.ID, func(exists bool) error {
				if !exists {
					return nil
				}
				return s.issues.Reporter(libraryTask).Reconcile(ctx, fileScope(candidate.ID), fileIssues(candidate, outcome))
			})
			if err != nil {
				slog.ErrorContext(ctx, "record library transcode outcome", "file", candidate.Path, "error", err)
			}
			return err
		},
	})
	return err
}
