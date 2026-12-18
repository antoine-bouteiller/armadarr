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
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/titlelabel"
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
	IndexerName string `json:"indexer_name"`
	Quality     string `json:"quality"`
	SizeBytes   int64  `json:"size_bytes"`
	Score       *int64 `json:"score"`
}

type historyGroup struct {
	ids      []int32
	event    sqlc.HistoryEvent
	title    string
	year     int32
	grab     historyData // an import's grab
	files    map[int32]int64
	episodes []titlelabel.Episode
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
			grab := data
			if row.Event == sqlc.HistoryEventImported {
				grab = historyData{}
				if err := json.Unmarshal([]byte(row.GrabData), &grab); err != nil {
					return nil, fmt.Errorf("decode grab of history row %d: %w", row.ID, err)
				}
			}
			groups = append(groups, historyGroup{
				event: row.Event, title: row.Title, year: row.Year, grab: grab, files: map[int32]int64{},
			})
		}
		group := &groups[i]
		group.ids = append(group.ids, row.ID)
		if row.SeasonNumber != nil && row.EpisodeNumber != nil {
			group.episodes = append(group.episodes, titlelabel.Episode{Season: *row.SeasonNumber, Number: *row.EpisodeNumber})
		}
		if row.FileID != nil && row.FileSize != nil {
			group.files[*row.FileID] = *row.FileSize
		}
	}
	return groups, nil
}
