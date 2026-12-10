package downloadclients

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
)

const (
	stallSampleInterval = 10 * time.Minute
	stallStrikeLimit    = 5
)

type stallCleanup struct {
	nextSample time.Time
	strikes    map[stallKey]int
}

type stallKey struct {
	id            string
	added         time.Time
	movie, series int32
}

func (s *stallCleanup) observe(ctx context.Context, now time.Time, items []Item, session Session, locked *activity.Locked) error {
	due := s.candidates(now, items)
	if len(due) == 0 {
		return nil
	}
	stillStalled := func(live Item) bool {
		prior, ok := due[live.ID]
		return ok && stalled(live) && live.AddedAt.Equal(prior.AddedAt) && live.Name == prior.Name && live.Category == prior.Category
	}
	return deleteLive(ctx, session, slices.Sorted(maps.Keys(due)), stillStalled, func(recordCtx context.Context, live []string) error {
		for _, id := range live {
			delete(s.strikes, strikeKey(due[id]))
		}
		return locked.RemovedStalled(recordCtx, live)
	})
}

func (s *stallCleanup) candidates(now time.Time, items []Item) map[string]Item {
	sample := !now.Before(s.nextSample)
	if sample {
		s.nextSample = now.Add(stallSampleInterval)
	} else if len(s.strikes) == 0 {
		return nil
	}
	due := make(map[string]Item)
	next := make(map[stallKey]int)
	for _, item := range items {
		if item.Link == nil || item.Link.Imported || strings.TrimSpace(item.Name) == "" || (item.Link.MovieID == 0 && len(item.Link.EpisodeIDs) == 0) {
			continue
		}
		key := strikeKey(item)
		count := s.strikes[key]
		if sample && stalled(item) {
			count = min(count+1, stallStrikeLimit)
			if count == stallStrikeLimit {
				due[item.ID] = item
			}
		}
		if count > 0 {
			next[key] = count
		}
	}
	s.strikes = next
	return due
}

func strikeKey(item Item) stallKey {
	return stallKey{item.ID, item.AddedAt, item.Link.MovieID, item.Link.SeriesID}
}

func stalled(item Item) bool {
	return item.Status == Stalled || item.Status == Downloading && item.ETA == 0
}
