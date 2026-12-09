package activity

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// MatchesID checks the queue key and its alternative representation.
func (link Link) MatchesID(id string) bool {
	return id != "" && (id == link.ItemID || id == link.AlternateID)
}

func (state *clientState) hasID(id string) bool {
	_, present := state.present[id]
	return present || state.aliases[id] != ""
}

func (state *clientState) rememberAlias(key, alias string) {
	if alias != "" {
		if state.aliases == nil {
			state.aliases = make(map[string]string)
		}
		state.aliases[alias] = key
	}
}

// A legacy poll may have only the queue key; preserve aliases proven at grab time.
// Conversely metadata may expose the other hash only after the torrent was linked.
func (locked *Locked) syncAliases(next *clientState, links []record) error {
	for _, link := range links {
		item, present := next.present[link.ItemID]
		if !present || link.AlternateID == "" {
			continue
		}
		if item.AlternateID != "" && item.AlternateID != link.AlternateID {
			return errIdentity
		}
		item.AlternateID = link.AlternateID
		next.present[item.ID] = item
	}
	for _, item := range next.present {
		if item.AlternateID == "" && next.session == locked.state.session {
			if previous := locked.state.present[item.ID]; previous.AlternateID != "" {
				item.AlternateID = previous.AlternateID
				next.present[item.ID] = item
			}
		}
		if item.AlternateID == "" {
			continue
		}
		if !validID(item.AlternateID) || next.hasID(item.AlternateID) {
			return errIdentity
		}
		next.rememberAlias(item.ID, item.AlternateID)
	}
	return nil
}

func (locked *Locked) persistAliases(ctx context.Context, transaction pgx.Tx, next *clientState) error {
	if len(next.aliases) == 0 {
		return nil
	}
	var keys, aliases []string
	for alias, key := range next.aliases {
		keys, aliases = append(keys, key), append(aliases, alias)
	}
	// Update only an existing attribution. Unmanaged items contribute presence, not ownership.
	_, err := transaction.Exec(ctx, `UPDATE activity_links l SET alternate_hash = observed.alias
		FROM unnest($2::text[], $3::text[]) AS observed(key, alias)
		WHERE l.client_id = $1 AND l.item_id = observed.key AND l.alternate_hash IS DISTINCT FROM observed.alias`, locked.id, keys, aliases)
	return err
}

// replacementKey finds a live key sharing either identity of a no-longer-keyed link.
func (state *clientState) replacementKey(link Link) (string, error) {
	var key string
	for _, id := range []string{link.ItemID, link.AlternateID} {
		match := state.aliases[id]
		if _, present := state.present[id]; present {
			match = id
		}
		if match != "" {
			if key != "" && match != key {
				return "", errIdentity
			}
			key = match
		}
	}
	return key, nil
}
