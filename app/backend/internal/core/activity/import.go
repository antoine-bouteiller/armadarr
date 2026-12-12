package activity

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Check the observed queue key, not just an alias or a provisional grab.
func (locked *Locked) checkImportSession(session uuid.UUID, link Link) error {
	if _, present := locked.state.present[link.ItemID]; !present || !locked.Ready(session) || link.ClientID != locked.id || link.LinkedAt.IsZero() {
		return ErrConflict
	}
	return nil
}

const liveImportLink = `l.client_id=$1 AND l.item_id=$2 AND l.linked_at=$3 AND NOT l.pending AND NOT l.awaiting_observation`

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
	tag, err := locked.s.pool.Exec(ctx, `
UPDATE activity_links l SET inspected_episode_ids=ARRAY(
  SELECT id FROM episodes WHERE series_id=l.series_id
    AND (id=ANY($4::integer[]) OR (NOT $5 AND id=ANY(COALESCE(l.inspected_episode_ids, l.episode_ids))))
  ORDER BY id
)
WHERE `+liveImportLink+` AND l.series_id IS NOT NULL
  AND (SELECT count(*) FROM episodes WHERE series_id=l.series_id AND id=ANY($4))=cardinality($4)`, locked.id, link.ItemID, link.LinkedAt, matched, conclusive)
	if err == nil && tag.RowsAffected() != 1 {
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

const eligibleImportTarget = `(
  (l.movie_id=$4 AND $5=0 AND $6=0) OR
  (l.series_id=$5 AND $4=0 AND EXISTS (SELECT FROM episodes e WHERE e.series_id=l.series_id AND e.id=$6))
)`

const targetWasImported = `EXISTS (
  SELECT FROM history h WHERE h.download_id IN (l.item_id, l.alternate_hash) AND h.event='imported'
    AND h.occurred_at >= l.linked_at AND h.data::jsonb->>'client_id' = l.client_id::text
    AND ((h.movie_id=l.movie_id AND h.episode_id IS NULL) OR (h.series_id=l.series_id AND h.episode_id=episode.id))
)`

type importReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func (locked *Locked) importArgs(session uuid.UUID, link Link, target ImportTarget) ([]any, error) {
	if err := locked.checkImportSession(session, link); err != nil {
		return nil, err
	}
	return []any{locked.id, link.ItemID, link.LinkedAt, target.MovieID, target.SeriesID, target.EpisodeID}, nil
}

func importCredited(ctx context.Context, db importReader, args []any, lock string) (bool, error) {
	var credited bool
	err := db.QueryRow(ctx, `SELECT `+targetWasImported+`
FROM activity_links l CROSS JOIN (SELECT $6::integer AS id) episode
WHERE `+liveImportLink+` AND `+eligibleImportTarget+lock, args...).Scan(&credited)
	return credited, importRowError(err)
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
	args, err := locked.importArgs(session, link, target)
	if err != nil {
		return false, err
	}
	return importCredited(ctx, locked.s.pool, args, "")
}

// RecordImport credits a publication and clears any failure for its exact manifest subject
// in the caller's catalog/journal transaction under the client gate. Propagate any error,
// including ErrImportCredited, to roll back.
func (locked *Locked) RecordImport(ctx context.Context, transaction pgx.Tx, session uuid.UUID, link Link, subject string, target ImportTarget) error {
	args, err := locked.importArgs(session, link, target)
	if err != nil {
		return err
	}
	credited, err := importCredited(ctx, transaction, args, " FOR UPDATE OF l")
	if err != nil {
		return err
	}
	if credited {
		return ErrImportCredited
	}
	var id int32
	err = transaction.QueryRow(ctx, `
INSERT INTO history (occurred_at, event, movie_id, series_id, episode_id, source_title, download_id, data)
SELECT now(), 'imported', l.movie_id, l.series_id, nullif($6,0), l.source_title, l.item_id,
       json_build_object('client_id', l.client_id)::text
FROM activity_links l WHERE `+liveImportLink+` AND `+eligibleImportTarget+`
RETURNING id`, args...).Scan(&id)
	if err != nil {
		return importRowError(err)
	}
	_, err = transaction.Exec(ctx, `DELETE FROM issues
WHERE source='downloads.import' AND scope=$1 AND subject=$2 AND reason IN ('import_failed','import_file_failed','transcode_failed')`,
		locked.importScope(link.ItemID), subject)
	return safe(err)
}
