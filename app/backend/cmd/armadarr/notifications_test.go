package main

import (
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

func TestServerWithoutTelegramClearsPreviousRefusal(t *testing.T) {
	db := dbtest.New(t)
	pool, err := database.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store := tasks.NewStore(pool)
	if err := store.Reporter("notifications.telegram").Reconcile(t.Context(), "send", []tasks.Issue{{Subject: "Telegram", Reason: "telegram_refused"}}); err != nil {
		t.Fatal(err)
	}
	app := start(t, db)
	waitHealthy(t, app.health, app.done)
	eventually(t, app.done, "unconfigured notifier to clear the refusal", func() bool {
		issues, err := store.ListIssues(t.Context(), true)
		if err != nil {
			t.Fatal(err)
		}
		for _, issue := range issues {
			if issue.Source == "notifications.telegram" {
				return false
			}
		}
		return true
	})
}
