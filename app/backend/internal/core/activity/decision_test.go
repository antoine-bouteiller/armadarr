package activity

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func TestUnchangedAmbiguityPreservesIssueStateAcrossSessions(t *testing.T) {
	for _, change := range []string{"restart", "settings save"} {
		t.Run(change, func(t *testing.T) {
			test := setup(t)
			ctx := t.Context()
			item := Item{ID: "same-key", Name: "Same.Identification", Category: "films"}
			match := func(context.Context, Item, bool, bool) (Identification, error) {
				return Identification{Ambiguous: true}, nil
			}
			issues := tasks.NewStore(test.pool)
			observe := func(session uuid.UUID) {
				test.lock(t, 1, func(locked *Locked) {
					check(t, locked.Reconcile(ctx, session, "films", "tv", []Item{item}, match))
				})
			}
			list := func(includeDismissed bool) []tasks.StoredIssue {
				t.Helper()
				found, err := issues.ListIssues(ctx, includeDismissed)
				check(t, err)
				return found
			}
			observe(testSession)
			initial := list(false)
			if len(initial) != 1 {
				t.Fatalf("expected an ambiguity: %+v", initial)
			}
			check(t, issues.MarkNotified(ctx, initial[0].ID, initial[0].FirstSeenAt))
			check(t, issues.DismissIssue(ctx, initial[0].ID))
			before := list(true)
			if len(before) != 1 || before[0].DismissedAt == nil || before[0].NotifiedAt == nil {
				t.Fatalf("expected a dismissed and notified issue: %+v", before)
			}

			if change == "restart" {
				test.Store = NewStore(test.pool)
			}
			observe(otherSession)
			if visible := list(false); len(visible) != 0 {
				t.Errorf("reopened a dismissed ambiguity: %+v", visible)
			}
			after := list(true)
			if len(after) != 1 || !after[0].FirstSeenAt.Equal(before[0].FirstSeenAt) || after[0].DismissedAt == nil ||
				!after[0].DismissedAt.Equal(*before[0].DismissedAt) || after[0].NotifiedAt == nil || !after[0].NotifiedAt.Equal(*before[0].NotifiedAt) {
				t.Fatalf("lost first-seen, dismissal or notification state: before %+v; after %+v", before, after)
			}
			if after[0].ID == before[0].ID {
				t.Fatalf("new session reused decision ID %d", after[0].ID)
			}
			test.lock(t, 1, func(locked *Locked) {
				if err := locked.ConfirmIssue(ctx, otherSession, item.ID, before[0].ID, Media{MovieID: 1}); !errors.Is(err, ErrConflict) {
					t.Fatalf("old decision on a ready session = %v; want attribution conflict", err)
				}
				check(t, locked.ConfirmIssue(ctx, otherSession, item.ID, after[0].ID, Media{MovieID: 1}))
			})
		})
	}
}

func TestChangedAmbiguityRejectsThePreviousConfirmation(t *testing.T) {
	for _, change := range []string{"same session", "after restart"} {
		t.Run(change, func(t *testing.T) {
			test := setup(t)
			ctx := t.Context()
			item := Item{ID: "same-key", Name: "First.Identification", Category: "films"}
			match := func(context.Context, Item, bool, bool) (Identification, error) {
				return Identification{Ambiguous: true}, nil
			}
			issueID := func() int32 {
				t.Helper()
				issues, err := tasks.NewStore(test.pool).ListIssues(ctx, false)
				check(t, err)
				if len(issues) != 1 || issues[0].Reason != "ambiguous_download" || issues[0].Subject != item.ID {
					t.Fatalf("expected one ambiguity at %q: %+v", item.ID, issues)
				}
				return issues[0].ID
			}
			session := testSession
			poll := func() {
				test.lock(t, 1, func(locked *Locked) {
					check(t, locked.Reconcile(ctx, session, "films", "tv", []Item{item}, match))
				})
			}
			poll()
			previous := issueID()
			poll()
			if current := issueID(); current != previous {
				t.Fatalf("an unchanged live ambiguity replaced issue %d with %d", previous, current)
			}
			if change == "after restart" {
				test.Store = NewStore(test.pool)
				session = otherSession
			}
			item.Name = "Second.Identification"
			poll()
			test.lock(t, 1, func(locked *Locked) {
				if err := locked.ConfirmIssue(ctx, session, item.ID, previous, Media{MovieID: 1}); !errors.Is(err, ErrConflict) {
					t.Fatalf("delayed confirmation = %v; want attribution conflict", err)
				}
				check(t, locked.ConfirmIssue(ctx, session, item.ID, issueID(), Media{MovieID: 2}))
			})
			links, err := test.Links(ctx, 1)
			check(t, err)
			if len(links) != 1 || links[0].MovieID != 2 || links[0].Origin != "operator" {
				t.Fatalf("expected only the fresh confirmation: %+v", links)
			}
		})
	}
}
