package activity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity/internal/sqlc"
)

// Accepted records a proven add atomically. A recording failure requires observing the client again.
func (locked *Locked) Accepted(ctx context.Context, grab Grab) (err error) {
	if grab.ClientID != locked.id {
		return errIdentity
	}
	defer func() {
		if err != nil {
			locked.Uncertain()
		}
	}()
	if !validID(grab.ItemID) || !validID(grab.InfoHash) || grab.AlternateID != "" && !validID(grab.AlternateID) || grab.Origin != "manual" && grab.Origin != "automatic" {
		return errIdentity
	}
	media, err := grab.normalized()
	if err != nil {
		return err
	}
	if locked.Present(grab.ItemID) || locked.Present(grab.AlternateID) {
		return ErrConflict
	}
	title := grab.ListingTitle
	if title == "" {
		title = grab.SourceTitle
	}
	link := record{
		Link:        Link{Media: media, ClientID: grab.ClientID, ItemID: grab.ItemID, AlternateID: grab.AlternateID, Origin: "grabbed"},
		sourceTitle: display(grab.SourceTitle), hash: strings.ToLower(grab.InfoHash),
		quality: grab.Quality, indexerID: grab.IndexerID, awaitingObservation: true, titleFingerprint: fingerprint(title),
	}
	fields := map[string]any{
		"client_id": grab.ClientID, "client_name": display(grab.ClientName),
		"indexer_id": grab.IndexerID, "indexer_name": display(grab.IndexerName),
		"quality": grab.Quality, "origin": grab.Origin,
	}
	if grab.SizeBytes > 0 {
		fields["size_bytes"] = grab.SizeBytes
	}
	if grab.Score != nil {
		fields["score"] = *grab.Score
	}
	data, _ := json.Marshal(fields)
	err = pgx.BeginFunc(ctx, locked.s.pool, func(transaction pgx.Tx) error {
		queries := locked.s.queries.WithTx(transaction)
		if err := insertLink(ctx, queries, link); err != nil {
			return err
		}
		return addHistory(ctx, queries, link, sqlc.HistoryEventGrabbed, data)
	})
	if err != nil {
		return safe(err)
	}
	locked.s.mu.Lock()
	defer locked.s.mu.Unlock()
	locked.s.clients[locked.id] = locked.state
	locked.state.present[grab.ItemID] = Item{ID: grab.ItemID, Name: link.sourceTitle, AlternateID: grab.AlternateID}
	locked.state.rememberAlias(grab.ItemID, grab.AlternateID)
	return nil
}

// Blocked checks the resolved hash across indexers, falling back to exact listing identity only without a hash.
func (s *Store) Blocked(ctx context.Context, media Media, title string, indexerID int32, hashes ...string) (bool, error) {
	aliases := make([]string, 0, len(hashes))
	for _, hash := range hashes {
		if hash != "" {
			aliases = append(aliases, strings.ToLower(hash))
		}
	}
	blocked, err := s.queries.IsBlocked(ctx, sqlc.IsBlockedParams{
		MovieID: media.MovieID, SeriesID: media.SeriesID, Hashes: aliases, TitleFingerprint: fingerprint(title), IndexerID: indexerID,
	})
	return blocked, safe(err)
}

func fingerprint(title string) string {
	digest := sha256.Sum256([]byte(title))
	return hex.EncodeToString(digest[:])
}
