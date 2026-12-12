package activity

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func absent(ctx context.Context, transaction pgx.Tx, link record, first bool) error {
	if len(link.remaining) > 0 && (link.Pending || first) {
		if link.Pending {
			return nil
		}
		_, err := transaction.Exec(ctx, `UPDATE activity_links SET pending=true WHERE client_id=$1 AND item_id=$2`, link.ClientID, link.ItemID)
		return err
	}
	return finish(ctx, transaction, link, "external", false)
}

func finish(ctx context.Context, transaction pgx.Tx, link record, origin string, blocklist bool) error {
	if blocklist {
		message := "Removed by operator"
		if origin == stallOrigin {
			message = "Removed stalled download"
		}
		_, err := transaction.Exec(ctx, `
INSERT INTO release_blocklist (movie_id, series_id, source_title, info_hash, indexer_id, quality, message, blocked_at, alternate_hash, title_fingerprint)
VALUES (nullif($1,0), nullif($2,0), $3, $4, (SELECT id FROM indexers WHERE id = $5), $6, $9, now(), nullif($7,''), nullif($8,''))`, link.MovieID, link.SeriesID, link.sourceTitle, link.hash, link.indexerID, link.quality, link.AlternateID, link.titleFingerprint, message)
		if err != nil {
			return err
		}
	}
	if origin != importedOrigin && len(link.remaining) > 0 {
		if link.SeriesID != 0 {
			link.EpisodeIDs = link.remaining
		}
		data, _ := json.Marshal(map[string]any{"client_id": link.ClientID, "origin": origin, "blocklisted": blocklist})
		if err := addHistory(ctx, transaction, link, "download_failed", data); err != nil {
			return err
		}
	}
	_, err := transaction.Exec(ctx, `DELETE FROM activity_links WHERE client_id=$1 AND item_id=$2`, link.ClientID, link.ItemID)
	return err
}

const (
	stallOrigin    = "stall_cleanup"
	importedOrigin = "imported"
)

// Removed records the explicit, acknowledged delete on this client. Absence alone is never sufficient.
func (locked *Locked) Removed(ctx context.Context, itemIDs []string) error {
	return locked.removed(ctx, itemIDs, "armadarr")
}

// RemovedStalled records an acknowledged automatic stalled-download delete; the reason survives storage retries.
func (locked *Locked) RemovedStalled(ctx context.Context, itemIDs []string) error {
	return locked.removed(ctx, itemIDs, stallOrigin)
}

// RemovedImported records an acknowledged delete of a settled download, without blocklisting or recording a failure.
func (locked *Locked) RemovedImported(ctx context.Context, itemIDs []string) error {
	return locked.removed(ctx, itemIDs, importedOrigin)
}

// SettledImportCoverage returns the live coverage when the observed generation imported all of it
// and has no import issue, including dismissed ones. It does not check the library files.
func (locked *Locked) SettledImportCoverage(ctx context.Context, session uuid.UUID, observed Link) (Media, bool, error) {
	if err := locked.checkImportSession(session, observed); err != nil {
		return Media{}, false, err
	}
	// Read the link and its issues together: catalog deletion can remove both at once.
	rows, err := readRecords(ctx, locked.s.pool, readLinks+`
WHERE `+liveImportLink+`
  AND NOT EXISTS (SELECT FROM issues WHERE source=$4 AND scope=$5)`,
		locked.id, observed.ItemID, observed.LinkedAt, ImportIssueSource, locked.importScope(observed.ItemID))
	if err != nil || len(rows) == 0 || !rows[0].Imported {
		return Media{}, false, safe(err)
	}
	live := rows[0]
	if live.MovieID != 0 {
		return Media{MovieID: live.MovieID}, true, nil
	}
	return Media{SeriesID: live.SeriesID, EpisodeIDs: live.EffectiveEpisodeIDs}, true, nil
}

func (locked *Locked) removed(ctx context.Context, itemIDs []string, origin string) error {
	state := locked.state
	for _, id := range itemIDs {
		if _, present := state.present[id]; present {
			if state.unrecordedDeletes == nil {
				state.unrecordedDeletes = make(map[string]string)
			}
			if _, queued := state.unrecordedDeletes[id]; !queued {
				state.unrecordedDeletes[id] = origin
			}
		}
	}
	if err := locked.storeDeletes(ctx); err != nil {
		return err
	}
	locked.report(ctx)
	return nil
}

// FlushDeletes persists acknowledged item deletions before the client configuration can be removed.
func (locked *Locked) FlushDeletes(ctx context.Context) error {
	return locked.storeDeletes(ctx)
}

func (locked *Locked) storeDeletes(ctx context.Context) error {
	clientID, state := locked.id, locked.state
	if len(state.unrecordedDeletes) == 0 {
		return nil
	}
	err := pgx.BeginFunc(ctx, locked.s.pool, func(transaction pgx.Tx) error {
		rows, err := records(ctx, transaction, &clientID, slices.Sorted(maps.Keys(state.unrecordedDeletes)))
		if err != nil {
			return err
		}
		for _, link := range rows {
			if !link.Pending {
				origin := state.unrecordedDeletes[link.ItemID]
				if err := finish(ctx, transaction, link, origin, origin != importedOrigin); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		state.uncertain = true
		return safe(err)
	}
	locked.s.mu.Lock()
	defer locked.s.mu.Unlock()
	for id := range state.unrecordedDeletes {
		delete(state.aliases, state.present[id].AlternateID)
		delete(state.present, id)
		delete(state.ambiguous, id)
	}
	state.unrecordedDeletes = nil
	return nil
}

// ResolveRemoval releases only a still-missing pending attribution. Dismissal is not a decision.
func (locked *Locked) ResolveRemoval(ctx context.Context, session uuid.UUID, itemID string, blocklist bool) error {
	clientID := locked.id
	if !locked.Ready(session) || locked.Present(itemID) {
		return ErrConflict
	}
	err := pgx.BeginFunc(ctx, locked.s.pool, func(transaction pgx.Tx) error {
		rows, err := records(ctx, transaction, &clientID, []string{itemID})
		if err != nil {
			return err
		}
		for _, link := range rows {
			if link.Pending {
				return finish(ctx, transaction, link, "operator", blocklist)
			}
		}
		return ErrConflict
	})
	if err != nil {
		return safe(err)
	}
	locked.report(ctx)
	return nil
}
