package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/notifications/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

type store struct{ *sqlc.Queries }

func newStore(pool *pgxpool.Pool) *store {
	return &store{sqlc.New(pool)}
}

// currentIssue rereads issue if it is still open at its first_seen_at. It reports false for an
// issue dismissed, deleted or restarted since it was listed.
func (s *store) currentIssue(ctx context.Context, issue tasks.StoredIssue) (tasks.StoredIssue, bool, error) {
	row, err := s.OpenIssue(ctx, sqlc.OpenIssueParams{ID: issue.ID, FirstSeenAt: issue.FirstSeenAt})
	if errors.Is(err, pgx.ErrNoRows) {
		return tasks.StoredIssue{}, false, nil
	}
	if err != nil {
		return tasks.StoredIssue{}, false, err
	}
	params := map[string]string{}
	if err := json.Unmarshal(row.Params, &params); err != nil {
		return tasks.StoredIssue{}, false, fmt.Errorf("decode issue params: %w", err)
	}
	current := tasks.StoredIssue{
		ID: row.ID, Source: tasks.IssueSource(row.Source), Scope: row.Scope,
		Issue:       tasks.Issue{Subject: row.Subject, Reason: tasks.IssueReason(row.Reason), Params: params},
		FirstSeenAt: row.FirstSeenAt,
	}
	if row.DismissedAt.Valid {
		current.DismissedAt = &row.DismissedAt.Time
	}
	if row.NotifiedAt.Valid {
		current.NotifiedAt = &row.NotifiedAt.Time
	}
	return current, true, nil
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
