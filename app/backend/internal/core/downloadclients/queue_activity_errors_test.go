package downloadclients

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func TestQueueActivityDecisionRequiresFreshObservation(t *testing.T) {
	ctx := t.Context()
	store := newQueueTestStore(t)
	client := createActivityClient(t, store)
	media := activity.Media{MovieID: createActivityMovie(t, store)}
	item := Item{ID: "ambiguous", Name: "First release name", Category: "films"}
	var pollErr error
	session := queueSession{
		poll: func(context.Context) ([]Item, error) { return []Item{item}, pollErr },
		add:  func(context.Context, Addition) error { return nil },
	}
	queue := NewQueue(store, nil, nil)
	queue.SetActivity(activity.NewStore(store.pool), func() activity.Identify {
		return func(context.Context, activity.Item, bool, bool) (activity.Identification, error) {
			return activity.Identification{Ambiguous: true}, nil
		}
	})
	sessionID := uuid.New()
	poller := &clientPoller{session: session, state: ClientState{SessionID: sessionID, Status: Connecting}}
	queue.clients[client.ID] = poller
	poll := func(want error) {
		t.Helper()
		if err := queue.poll(ctx, client, poller, session, sessionID); !errors.Is(err, want) {
			t.Fatalf("poll = %v; want %v", err, want)
		}
	}
	issueID := func() int32 {
		t.Helper()
		issues, err := tasks.NewStore(store.pool).ListIssues(ctx, false)
		if err != nil || len(issues) != 1 || issues[0].Subject != item.ID || issues[0].Reason != "ambiguous_download" {
			t.Fatalf("expected one ambiguity for %q: %+v (%v)", item.ID, issues, err)
		}
		return issues[0].ID
	}
	confirm := func(id int32, want error) {
		t.Helper()
		if err := queue.ConfirmCoverage(ctx, client.ID, item.ID, id, media); !errors.Is(err, want) {
			t.Errorf("confirm decision %d = %v; want %v", id, err, want)
		}
	}

	poll(nil)
	original := issueID()
	if err := queue.Add(ctx, client.ID, Addition{Magnet: "magnet:?xt=urn:btih:1234"}); err != nil {
		t.Fatal(err)
	}
	confirm(original, ErrClientUnavailable)

	poll(nil)

	pollErr = errors.New("temporary poll failure")
	poll(pollErr)
	confirm(original, ErrClientUnavailable)

	pollErr = nil
	poll(nil)
	confirm(original, nil)
}
