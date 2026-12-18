// Package notifications delivers messages from durable issues and download history.
package notifications

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/titlelabel"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/telegram"
)

type notifier struct {
	titles titlelabel.Resolver
	issues *tasks.Store
	store  *store
	client *telegram.Client
}

// Run polls until ctx is canceled. A nil client disables delivery.
func Run(ctx context.Context, pool *pgxpool.Pool, client *telegram.Client) {
	n := notifier{titlelabel.NewResolver(pool), tasks.NewStore(pool), newStore(pool), client}
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		if err := n.poll(ctx); err != nil && ctx.Err() == nil {
			slog.Error("notification poll failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

const day = 24 * time.Hour

func due(issue tasks.StoredIssue, now time.Time) bool {
	if issue.Source == "notifications.telegram" || issue.DismissedAt != nil {
		return false
	}
	// A missing subtitle is silent until the subtitles domain enables its alert.
	if issue.Source == "subtitles.search" && issue.Reason == "missing_subtitle" && issue.Params["alert"] != "true" {
		return false
	}
	if issue.NotifiedAt == nil {
		return true
	}
	age := now.Sub(issue.FirstSeenAt)
	var offset time.Duration
	switch {
	case age >= 7*day:
		offset = age.Truncate(7 * day)
	case age >= 3*day:
		offset = 3 * day
	}
	return issue.NotifiedAt.Before(issue.FirstSeenAt.Add(offset))
}

func (n notifier) poll(ctx context.Context) error {
	reporter := n.issues.Reporter("notifications.telegram")
	if n.client == nil {
		return errors.Join(n.store.SkipPendingHistory(ctx), reporter.Reconcile(ctx, "send", nil))
	}

	cleared := false
	send := func(text string) (bool, error) {
		err := n.client.Send(ctx, text)
		if refusal, ok := errors.AsType[*telegram.Refusal](err); ok {
			issue := tasks.Issue{Subject: "Telegram", Reason: "telegram_refused", Params: map[string]string{
				"status": strconv.Itoa(refusal.Status), "error": refusal.Description,
			}}
			return false, reporter.Reconcile(ctx, "send", []tasks.Issue{issue})
		}
		if err != nil {
			return false, nil
		}
		if !cleared {
			// Keep the message retriable until the previous refusal is durably cleared.
			if err := reporter.Reconcile(ctx, "send", nil); err != nil {
				return false, err
			}
			cleared = true
		}
		return true, nil
	}

	issues, err := n.issues.ListIssues(ctx, false)
	if err != nil {
		return err
	}
	for _, issue := range slices.Backward(issues) {
		now := time.Now()
		if !due(issue, now) {
			continue
		}
		// A previous send may have waited for Telegram while this issue was dismissed, replaced or
		// changed, so decide and render from the current row.
		issue, open, err := n.store.currentIssue(ctx, issue)
		if err != nil {
			return err
		}
		if !open || !due(issue, now) {
			continue
		}
		titles, err := n.titles.Issues(ctx, []int32{issue.ID})
		if err != nil {
			return err
		}
		if ok, err := send(issueMessage(issue, titles[issue.ID], now)); !ok {
			return err
		}
		if err := n.issues.MarkNotified(ctx, issue.ID, issue.FirstSeenAt); err != nil {
			return err
		}
	}
	groups, err := n.store.pending(ctx)
	if err != nil {
		return err
	}
	for _, group := range groups {
		if ok, err := send(group.message()); !ok {
			return err
		}
		if err := n.store.MarkHistoryNotified(ctx, group.ids); err != nil {
			return err
		}
	}
	return nil
}
