package activity

import (
	"context"
	"maps"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func TestPendingIssuesDescribeTheirOwnSanitizedReleaseAndCoverage(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	if _, err := test.pool.Exec(ctx, `UPDATE movies SET title='https://secret.invalid/movie' WHERE id=1;
		UPDATE download_clients SET name='https://secret.invalid/client' WHERE id=2`); err != nil {
		t.Fatal(err)
	}
	const id = "same-hash"
	for _, client := range []int32{1, 2} {
		test.lock(t, client, func(locked *Locked) {
			item := Item{ID: id, Name: "Show.S01E02E04.WEB", Category: "shared"}
			media := Media{SeriesID: 1, EpisodeIDs: []int32{2, 4}}
			if client == 2 {
				item.Name = "magnet:?passkey=secret"
				media = Media{MovieID: 1}
			}
			check(t, locked.Reconcile(ctx, testSession, "shared", "shared", []Item{item}, func(context.Context, Item, bool, bool) (Identification, error) {
				return Identification{Media: media}, nil
			}))
		})
	}
	test.Store = NewStore(test.pool)
	for _, client := range []int32{1, 2} {
		test.lock(t, client, func(locked *Locked) { check(t, locked.Reconcile(ctx, otherSession, "shared", "shared", nil, nil)) })
	}
	issues, err := tasks.NewStore(test.pool).ListIssues(ctx, false)
	check(t, err)
	if len(issues) != 2 {
		t.Fatalf("expected two pending removals for %s: %+v", id, issues)
	}
	for _, issue := range issues {
		var reason tasks.IssueReason
		var want map[string]string
		switch issue.Scope {
		case "1":
			reason = "pending_removal_with_episodes"
			want = map[string]string{"release": "Show.S01E02E04.WEB", "client": "One", "clientId": "1", "title": "Show", "episodes": "S01E02, S01E04"}
		case "2":
			reason = "pending_removal"
			want = map[string]string{"release": "[redacted]", "client": "[redacted]", "clientId": "2", "title": "[redacted]", "kind": "movie"}
		default:
			t.Fatalf("unexpected originating client: %s", issue.Scope)
		}
		if issue.Subject != id || issue.Reason != reason || !maps.Equal(issue.Params, want) {
			t.Errorf("pending issue for client %s = %+v, want %s with %v", issue.Scope, issue, reason, want)
		}
	}
}
