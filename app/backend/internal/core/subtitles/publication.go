package subtitles

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/internal/sqlc"
)

// Delete retires only the displayed generation. The journal owns the backup until commit.
func (s *Service) Delete(ctx context.Context, id int32, generation library.FileIdentity) error {
	var before observation
	var sub library.SubtitleFile
	err := s.catalog.WithSubtitleLock(ctx, func() error {
		var file *os.File
		var err error
		before, file, sub, err = s.forSidecar(ctx, id)
		if err != nil {
			return err
		}
		defer file.Close()
		return before.confirm(sub, generation)
	})
	if err != nil {
		return err
	}
	return s.publish(ctx, before, sub.Path, nil, issueChange{}, func(current observation) (*library.FileIdentity, error) {
		row, err := current.sidecar(id)
		if err != nil {
			return nil, err
		}
		if row.Path != sub.Path {
			return nil, errStale
		}
		return &generation, current.confirm(row, generation)
	}, func(txn pgx.Tx, _ library.FileIdentity) error {
		queries := s.queries.WithTx(txn)
		rows, err := queries.DeleteSubtitle(ctx, sqlc.DeleteSubtitleParams{ID: id, MediaFileID: before.file.ID})
		if err != nil {
			return err
		}
		if rows != 1 {
			return errStale
		}
		return before.event(ctx, queries, "subtitle_deleted", filepath.Base(sub.Path), historyData{Language: sub.Language})
	})
}

// publish stages outside the catalog lock. authorize returns the exact occupant to back up,
// or nil for an exclusive new install. A nil body means deletion.
func (s *Service) publish(ctx context.Context, before observation, path string, body []byte, change issueChange, authorize func(observation) (*library.FileIdentity, error), commit func(pgx.Tx, library.FileIdentity) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	rel, err := before.root.SubtitlePath(before.title.Path, before.file.Path, path)
	if err != nil {
		return err
	}
	operation, err := s.catalog.BeginPublication(ctx, before.root.ID, filepath.Base(before.title.Path))
	if err != nil {
		return err
	}
	const stage = "sidecar"
	var staged library.FileIdentity
	var plan library.PublicationPlan
	if body != nil {
		file, err := operation.Stage().OpenFile(stage, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return errors.Join(err, operation.Discard(context.WithoutCancel(ctx)))
		}
		_, writeErr := file.Write(body)
		info, statErr := file.Stat()
		err = errors.Join(writeErr, statErr, file.Close())
		if err != nil {
			return errors.Join(err, operation.Discard(context.WithoutCancel(ctx)))
		}
		staged = library.IdentifyFile(info)
		change.generation = &staged
		plan.Installs = []library.PublicationInstall{{Stage: stage, Path: rel}}
	}
	err = operation.Finish(ctx, func() (library.PublicationPlan, error) {
		current, err := s.current(ctx, before, true)
		if err != nil {
			return plan, err
		}
		backup, err := authorize(current)
		if err != nil {
			return plan, err
		}
		if backup != nil {
			plan.Backups = []library.PublicationBackup{{Identity: *backup, Path: rel}}
		}
		return plan, ctx.Err()
	}, func(txn pgx.Tx) error {
		if body != nil {
			file, identity, err := before.open(path)
			if err != nil {
				return err
			}
			defer file.Close()
			if identity != staged {
				return errStale
			}
			return commit(txn, identity)
		}
		return commit(txn, library.FileIdentity{})
	})
	if err != nil {
		return err
	}
	cleanup := context.WithoutCancel(ctx)
	return s.catalog.WithSubtitleLock(cleanup, func() error {
		s.refreshCommitted(cleanup, before.titleID, change)
		return nil
	})
}
