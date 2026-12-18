package activity

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity/internal/sqlc"
)

// Check the observed queue key, not just an alias or a provisional grab.
func (locked *Locked) checkImportSession(session uuid.UUID, link Link) error {
	if _, present := locked.state.present[link.ItemID]; !present || !locked.Ready(session) || link.ClientID != locked.id || link.LinkedAt.IsZero() {
		return ErrConflict
	}
	return nil
}

// RecordInspection stores actual series coverage for a live link. When inconclusive it retains
// previous holdings and adds matches; do not call it for a transient failure or a movie.
func (locked *Locked) RecordInspection(ctx context.Context, session uuid.UUID, link Link, matched []int32, conclusive bool) error {
	if err := locked.checkImportSession(session, link); err != nil {
		return err
	}
	// An empty list is conclusive evidence of no holds, not NULL (the uninspected state).
	matched = append([]int32{}, matched...)
	slices.Sort(matched)
	matched = slices.Compact(matched)
	count, err := locked.s.queries.RecordInspection(ctx, sqlc.RecordInspectionParams{
		ClientID: locked.id, ItemID: link.ItemID, LinkedAt: link.LinkedAt, Matched: matched, Conclusive: conclusive,
	})
	if err == nil && count != 1 {
		return ErrConflict
	}
	return safe(err)
}

// ImportTarget is either one movie or one episode of a series, independent of the prediction.
type ImportTarget struct {
	MovieID, SeriesID, EpisodeID int32
}

// ErrImportCredited means this generation already published the target. Roll back the replay.
var ErrImportCredited = errors.New("download target already imported")

func (locked *Locked) importCreditParams(link Link, target ImportTarget) sqlc.ImportCreditedParams {
	return sqlc.ImportCreditedParams{
		ClientID: locked.id, ItemID: link.ItemID, LinkedAt: link.LinkedAt,
		MovieID: target.MovieID, SeriesID: target.SeriesID, EpisodeID: target.EpisodeID,
	}
}

func importRowError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrConflict
	}
	return safe(err)
}

// ImportCredited checks eligibility and prior credit. Call under the client gate and catalog
// lock, before installing prepared files. An ineligible target or stale link returns ErrConflict.
func (locked *Locked) ImportCredited(ctx context.Context, session uuid.UUID, link Link, target ImportTarget) (bool, error) {
	if err := locked.checkImportSession(session, link); err != nil {
		return false, err
	}
	credited, err := locked.s.queries.ImportCredited(ctx, locked.importCreditParams(link, target))
	return credited, importRowError(err)
}

// RecordImport credits a publication and clears any failure for its exact manifest subject
// in the caller's catalog/journal transaction under the client gate. Propagate any error,
// including ErrImportCredited, to roll back.
func (locked *Locked) RecordImport(ctx context.Context, transaction pgx.Tx, session uuid.UUID, link Link, subject string, target ImportTarget) error {
	if err := locked.checkImportSession(session, link); err != nil {
		return err
	}
	queries := locked.s.queries.WithTx(transaction)
	params := locked.importCreditParams(link, target)
	credited, err := queries.LockImportCredited(ctx, sqlc.LockImportCreditedParams(params))
	if err != nil {
		return importRowError(err)
	}
	if credited {
		return ErrImportCredited
	}
	if _, err := queries.RecordImport(ctx, sqlc.RecordImportParams(params)); err != nil {
		return importRowError(err)
	}
	err = queries.ClearImportFailure(ctx, sqlc.ClearImportFailureParams{Scope: locked.importScope(link.ItemID), Subject: subject})
	return safe(err)
}
