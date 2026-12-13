package notifications

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/notifications/internal/sqlc"
)

type store struct{ *sqlc.Queries }

func newStore(pool *pgxpool.Pool) *store {
	return &store{sqlc.New(pool)}
}

type historyData struct {
	ClientID    int32  `json:"client_id"`
	ClientName  string `json:"client_name"`
	IndexerName string `json:"indexer_name"`
	Quality     string `json:"quality"`
	Origin      string `json:"origin"`
}

type historyEpisode struct{ season, number int32 }

type historyGroup struct {
	ids         []int32
	event       sqlc.HistoryEvent
	title       string
	year        int32
	sourceTitle string
	data        historyData
	episodes    []historyEpisode
}

func (s *store) pending(ctx context.Context) ([]historyGroup, error) {
	rows, err := s.PendingHistory(ctx)
	if err != nil {
		return nil, fmt.Errorf("read pending history: %w", err)
	}
	type key struct {
		event      sqlc.HistoryEvent
		clientID   int32
		downloadID string
	}
	var groups []historyGroup
	indices := make(map[key]int)
	for _, row := range rows {
		var data historyData
		if err := json.Unmarshal([]byte(row.Data), &data); err != nil {
			return nil, fmt.Errorf("decode history row %d: %w", row.ID, err)
		}
		i := len(groups)
		// A row without a download identity cannot belong to another row's download.
		if row.DownloadID != nil && data.ClientID != 0 {
			k := key{row.Event, data.ClientID, *row.DownloadID}
			if prior, ok := indices[k]; ok {
				i = prior
			} else {
				indices[k] = i
			}
		}
		if i == len(groups) { // The first row has the group's lowest id and supplies its text.
			groups = append(groups, historyGroup{
				event: row.Event, title: row.Title, year: row.Year, sourceTitle: row.SourceTitle, data: data,
			})
		}
		group := &groups[i]
		group.ids = append(group.ids, row.ID)
		if row.SeasonNumber != nil && row.EpisodeNumber != nil {
			group.episodes = append(group.episodes, historyEpisode{*row.SeasonNumber, *row.EpisodeNumber})
		}
	}
	return groups, nil
}
