package downloadclients

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
)

func (q *Queue) reconcileActivity(ctx context.Context, locked *activity.Locked, client Client, session uuid.UUID, items []Item) ([]Item, error) {
	var categories struct {
		Movie  string `json:"movie_category"`
		Series string `json:"series_category"`
	}
	if client.Kind == KindQbittorrent {
		// Match the driver's defaults for old installations; an explicit empty category disables matching.
		categories.Movie, categories.Series = "movies", "tv"
	}
	if len(client.Settings) > 0 {
		if err := json.Unmarshal(client.Settings, &categories); err != nil {
			return nil, err
		}
	}
	observed := make([]activity.Item, len(items))
	for i, item := range items {
		observed[i] = activity.Item{ID: item.ID, AlternateID: item.AlternateID, Name: item.Name, Category: item.Category}
	}
	var match activity.Identify
	var loaded bool
	identify := func(ctx context.Context, item activity.Item, movie, series bool) (activity.Identification, error) {
		if !loaded && q.identify != nil {
			match, loaded = q.identify(), true
		}
		if match == nil {
			return activity.Identification{}, nil
		}
		return match(ctx, item, movie, series)
	}
	if err := locked.Reconcile(ctx, session, categories.Movie, categories.Series, observed, identify); err != nil {
		return nil, err
	}
	links, err := q.activity.Links(ctx, client.ID)
	if err != nil {
		return nil, err
	}
	byItem := make(map[string]*activity.Link, len(links))
	for _, link := range links {
		if !link.Pending {
			byItem[link.ItemID] = &link
		}
	}
	linked := make([]Item, len(items))
	for i, item := range items {
		item.Link = byItem[item.ID]
		linked[i] = item
	}
	return linked, nil
}

// ConfirmCoverage attributes a currently ambiguous torrent without recording a grab.
// The next successful poll publishes the updated link.
func (q *Queue) ConfirmCoverage(ctx context.Context, clientID int32, itemID string, issueID int32, media activity.Media) error {
	return q.activityAction(ctx, clientID, func(locked *activity.Locked, session uuid.UUID) error {
		return locked.ConfirmIssue(ctx, session, itemID, issueID, media)
	})
}

// ResolveRemoval chooses whether to blocklist coverage held after restart.
func (q *Queue) ResolveRemoval(ctx context.Context, clientID int32, itemID string, issueID int32, blocklist bool) error {
	return q.activityAction(ctx, clientID, func(locked *activity.Locked, session uuid.UUID) error {
		return locked.ResolveRemovalIssue(ctx, session, itemID, issueID, blocklist)
	})
}

func (q *Queue) activityAction(ctx context.Context, clientID int32, action func(*activity.Locked, uuid.UUID) error) error {
	if q.activity == nil {
		return ErrClientUnavailable
	}
	return q.activity.WithClient(ctx, clientID, func(locked *activity.Locked) error {
		// A restart cannot replace the session between this check and the local decision.
		q.mu.Lock()
		defer q.mu.Unlock()
		current := q.clients[clientID]
		if current == nil || current.session == nil || current.state.Status != Connected || !locked.Ready(current.state.SessionID) {
			return ErrClientUnavailable
		}
		return action(locked, current.state.SessionID)
	})
}
