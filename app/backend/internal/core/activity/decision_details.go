package activity

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

// pendingIssues supplies display details with the issue list: these torrents aren't in the queue.
func (locked *Locked) pendingIssues(ctx context.Context) ([]tasks.Issue, error) {
	rows, err := locked.s.pool.Query(ctx, `
SELECT l.item_id, l.source_title, c.name, coalesce(m.title, s.title), coalesce(m.year, s.year, 0),
       CASE WHEN l.series_id IS NULL THEN 'movie' ELSE 'series' END, ARRAY(
         SELECT ARRAY[e.season_number, e.episode_number] FROM episodes e
         WHERE e.series_id=l.series_id AND e.id=ANY(l.episode_ids)
         ORDER BY e.season_number, e.episode_number
       )
FROM activity_links l
JOIN download_clients c ON c.id=l.client_id
LEFT JOIN movies m ON m.id=l.movie_id
LEFT JOIN series s ON s.id=l.series_id
WHERE l.client_id=$1 AND l.pending`, locked.id)
	if err != nil {
		return nil, safe(err)
	}
	issues, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (tasks.Issue, error) {
		issue := tasks.Issue{Reason: pendingRemoval}
		var release, client, title, kind string
		var year int32
		var episodes [][]int32
		if err := row.Scan(&issue.Subject, &release, &client, &title, &year, &kind, &episodes); err != nil {
			return tasks.Issue{}, err
		}
		title = display(title)
		if year > 0 {
			title += fmt.Sprintf(" (%d)", year)
		}
		issue.Params = map[string]string{
			"release": display(release), "client": display(client), "clientId": strconv.FormatInt(int64(locked.id), 10),
			"title": title,
		}
		if len(episodes) > 0 {
			codes := make([]string, 0, len(episodes))
			for _, pair := range episodes {
				codes = append(codes, fmt.Sprintf("S%02dE%02d", pair[0], pair[1]))
			}
			issue.Reason = pendingRemovalWithEpisodes
			issue.Params["episodes"] = strings.Join(codes, ", ")
		} else {
			issue.Params["kind"] = kind
		}
		return issue, nil
	})
	return issues, safe(err)
}
