package activity

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

// pendingIssues supplies display details with the issue list: these torrents aren't in the queue.
func (locked *Locked) pendingIssues(ctx context.Context) ([]tasks.Issue, error) {
	rows, err := locked.s.queries.PendingIssues(ctx, locked.id)
	if err != nil {
		return nil, safe(err)
	}
	issues := make([]tasks.Issue, 0, len(rows))
	for _, row := range rows {
		issue := tasks.Issue{Subject: row.ItemID, Reason: pendingRemoval}
		title := display(row.Title)
		if row.Year > 0 {
			title += fmt.Sprintf(" (%d)", row.Year)
		}
		issue.Params = map[string]string{
			"release": display(row.SourceTitle), "client": display(row.ClientName), "clientId": strconv.FormatInt(int64(locked.id), 10),
			"title": title,
		}
		if len(row.Episodes) > 0 {
			codes := make([]string, 0, len(row.Episodes)/2)
			for i := 0; i < len(row.Episodes); i += 2 {
				codes = append(codes, fmt.Sprintf("S%02dE%02d", row.Episodes[i], row.Episodes[i+1]))
			}
			issue.Reason = pendingRemovalWithEpisodes
			issue.Params["episodes"] = strings.Join(codes, ", ")
		} else {
			issue.Params["kind"] = row.Kind
		}
		issues = append(issues, issue)
	}
	return issues, nil
}
