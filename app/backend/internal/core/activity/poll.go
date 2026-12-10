package activity

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Reconcile applies a complete successful poll. Failed identification leaves the old view intact.
// The caller must hold this gate from before starting the poll, not just on its completion.
func (locked *Locked) Reconcile(ctx context.Context, session uuid.UUID, movieCategory, seriesCategory string, items []Item, identify Identify) (err error) {
	clientID := locked.id
	if clientID <= 0 || session == uuid.Nil {
		return errIdentity
	}
	previous := locked.state
	first := previous.session == uuid.Nil
	newSession := previous.session != session
	defer func() {
		if err != nil {
			previous.uncertain = true
		}
	}()
	if err := locked.storeDeletes(ctx); err != nil {
		return err
	}
	rows, err := records(ctx, locked.s.pool, &clientID, nil)
	if err != nil {
		return safe(err)
	}
	existing := make(map[string]record, len(rows))
	for _, link := range rows {
		existing[link.ItemID] = link
	}
	next := &clientState{session: session, present: make(map[string]Item, len(items)), ambiguous: make(map[string]bool)}
	for _, item := range items {
		if !validID(item.ID) {
			return errIdentity
		}
		if _, duplicate := next.present[item.ID]; duplicate {
			return errIdentity
		}
		item.Name = display(item.Name)
		next.present[item.ID] = item
	}
	if err := locked.syncAliases(next, rows); err != nil {
		return err
	}
	rekeyed := make(map[string]string)
	var missing []string
	var provisional []record
	for _, old := range rows {
		if _, live := next.present[old.ItemID]; live {
			continue
		}
		key, err := next.replacementKey(old.Link)
		if err != nil {
			return err
		}
		if key == "" {
			if old.inObservationGrace && !old.Pending && len(old.remaining) > 0 {
				provisional = append(provisional, old)
			} else {
				missing = append(missing, old.ItemID)
			}
			continue
		}
		if _, linked := existing[key]; linked || rekeyed[key] != "" {
			return errIdentity
		}
		item := next.present[key]
		if item.AlternateID == "" {
			item.AlternateID = old.ItemID
			next.present[key] = item
			next.rememberAlias(key, old.ItemID)
		}
		rekeyed[key] = old.ItemID
	}

	var add []record
	var unattribute, resume, newDecisions []string
	var refreshDecisions []Item
	predictions := make(map[string]Media)
	for _, incoming := range items {
		item := next.present[incoming.ID]
		old, linked := existing[item.ID]
		oldKey := rekeyed[item.ID]
		if oldKey != "" {
			old, linked = existing[oldKey], true
			newDecisions = append(newDecisions, oldKey, item.ID)
		}
		if linked && old.Origin != "automatic" {
			if oldKey == "" && (old.Pending || old.awaitingObservation) {
				resume = append(resume, item.ID)
			}
			continue
		}
		movie := item.Category != "" && item.Category == movieCategory
		series := item.Category != "" && item.Category == seriesCategory
		var match Identification
		if movie || series {
			if identify == nil {
				return errMatch
			}
			match, err = identify(ctx, item, movie, series)
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return safe(err)
				}
				return errMatch
			}
		}
		if match.Ambiguous {
			next.ambiguous[item.ID] = true
			prior := previous.present[item.ID]
			if !first && (!previous.ambiguous[item.ID] || prior.Name != item.Name || prior.Category != item.Category) {
				newDecisions = append(newDecisions, item.ID)
			} else if newSession {
				refreshDecisions = append(refreshDecisions, item)
			}
		} else if match.MovieID != 0 || match.SeriesID != 0 || len(match.EpisodeIDs) > 0 {
			media, err := match.normalized()
			if err != nil || media.MovieID != 0 && !movie || media.SeriesID != 0 && !series {
				return ErrInvalidMedia
			}
			if linked && old.sourceTitle == item.Name && media.MovieID == old.MovieID && media.SeriesID == old.SeriesID {
				// A catalog-only prediction change is not a new attribution.
				if !slices.Equal(media.EpisodeIDs, old.prediction) {
					predictions[old.ItemID] = media
				}
				if oldKey == "" && old.Pending {
					resume = append(resume, item.ID)
				}
				continue
			}
			add = append(add, observed(clientID, item, media, "automatic"))
		}
		if linked {
			unattribute = append(unattribute, old.ItemID)
			delete(rekeyed, item.ID)
		}
	}
	err = pgx.BeginFunc(ctx, locked.s.pool, func(transaction pgx.Tx) error {
		if len(unattribute) > 0 {
			if _, err := transaction.Exec(ctx, `DELETE FROM activity_links WHERE client_id=$1 AND item_id=ANY($2)`, clientID, unattribute); err != nil {
				return err
			}
		}
		if len(resume) > 0 {
			if _, err := transaction.Exec(ctx, `UPDATE activity_links SET pending=false, awaiting_observation=false WHERE client_id=$1 AND item_id=ANY($2)`, clientID, resume); err != nil {
				return err
			}
		}
		for _, link := range add {
			if err := insertLink(ctx, transaction, link); err != nil {
				return err
			}
		}
		for itemID, media := range predictions {
			if err := validate(ctx, transaction, media); err != nil {
				return err
			}
			if _, err := transaction.Exec(ctx, `UPDATE activity_links SET episode_ids=$3 WHERE client_id=$1 AND item_id=$2`, clientID, itemID, media.EpisodeIDs); err != nil {
				return err
			}
		}
		for key, oldKey := range rekeyed {
			if _, err := transaction.Exec(ctx, `UPDATE activity_links SET item_id=$3, alternate_hash=$4, pending=false, awaiting_observation=false
				WHERE client_id=$1 AND item_id=$2`, clientID, oldKey, key, next.present[key].AlternateID); err != nil {
				return err
			}
		}
		if err := locked.persistAliases(ctx, transaction, next); err != nil {
			return err
		}
		if err := locked.refreshAmbiguityDecisions(ctx, transaction, refreshDecisions); err != nil {
			return err
		}
		if len(missing) == 0 {
			return locked.retireDecisionIssues(ctx, transaction, newDecisions)
		}
		// Imports and catalog updates may have committed while identifying the other items.
		gone, err := records(ctx, transaction, &clientID, missing)
		if err != nil {
			return err
		}
		for _, old := range gone {
			if first && !old.Pending && len(old.remaining) > 0 {
				newDecisions = append(newDecisions, old.ItemID)
			}
			if err := absent(ctx, transaction, old, first); err != nil {
				return err
			}
		}
		return locked.retireDecisionIssues(ctx, transaction, newDecisions)
	})
	if err != nil {
		return safe(err)
	}
	// An add acknowledgement can precede qBittorrent's asynchronous insertion.
	for _, link := range provisional {
		next.present[link.ItemID] = Item{ID: link.ItemID, Name: link.sourceTitle, AlternateID: link.AlternateID}
		next.rememberAlias(link.ItemID, link.AlternateID)
	}
	locked.s.mu.Lock()
	locked.s.clients[clientID] = next
	delete(locked.s.attempts, clientID)
	locked.state = next
	locked.s.mu.Unlock()
	locked.report(ctx)
	return nil
}

func observed(clientID int32, item Item, m Media, origin string) record {
	return record{Link: Link{Media: m, ClientID: clientID, ItemID: item.ID, AlternateID: item.AlternateID, Origin: origin}, sourceTitle: item.Name, hash: strings.ToLower(item.ID), quality: "Unknown"}
}

func (locked *Locked) report(ctx context.Context) {
	if err := locked.reconcileIssues(ctx); err != nil {
		slog.ErrorContext(ctx, "download activity issues not reconciled", "client", locked.id, "error", err)
	}
}

func (locked *Locked) reconcileIssues(ctx context.Context) error {
	state, clientID := locked.state, locked.id
	issues, err := locked.pendingIssues(ctx)
	if err != nil {
		return err
	}
	for id := range state.ambiguous {
		issues = append(issues, ambiguousIssue(state.present[id]))
	}
	return safe(locked.s.issues.Reconcile(ctx, strconv.FormatInt(int64(clientID), 10), issues))
}

// Clear drops the stopped client's observation and outstanding activity issues.
func (locked *Locked) Clear(ctx context.Context) error {
	if err := locked.storeDeletes(ctx); err != nil {
		return err
	}
	locked.s.mu.Lock()
	delete(locked.s.clients, locked.id)
	locked.s.mu.Unlock()
	return safe(locked.s.issues.Reconcile(ctx, strconv.Itoa(int(locked.id)), nil))
}

// Confirm records an operator's exact attribution, never a grab. An existing decision cannot be reassigned.
func (locked *Locked) Confirm(ctx context.Context, session uuid.UUID, itemID string, media Media) error {
	state := locked.state
	item, ok := state.present[itemID]
	if !ok || !locked.Ready(session) || !state.ambiguous[itemID] {
		return ErrConflict
	}
	m, err := media.normalized()
	if err != nil {
		return err
	}
	err = pgx.BeginFunc(ctx, locked.s.pool, func(transaction pgx.Tx) error {
		return insertLink(ctx, transaction, observed(locked.id, item, m, "operator"))
	})
	if err != nil {
		return safe(err)
	}
	delete(state.ambiguous, itemID)
	locked.report(ctx)
	return nil
}
