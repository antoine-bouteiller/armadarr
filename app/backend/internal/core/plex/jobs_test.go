package plex

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func TestSectionFailureRecordsRunIssueAndBacksOff(t *testing.T) {
	fixture := newScanFixture(t, nil)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/library/sections" {
			t.Errorf("unexpected request %s", r.URL)
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	must(t, fixture.store.save(ctx, linked(server.URL)))
	manager := tasks.NewManager(tasks.NewStore(fixture.store.pool))
	fixture.RegisterJobs(manager, fixture.catalog)
	done := make(chan error, 1)
	go func() { done <- manager.Run(ctx) }()
	defer func() { cancel(); must(t, <-done) }()
	for attempt, want := range []time.Duration{5, 10, 20, 40, 60, 60} {
		if attempt > 0 {
			manager.Request("plex.sync")
		}
		for {
			statuses, err := manager.List(ctx)
			must(t, err)
			index := slices.IndexFunc(statuses, func(s tasks.Status) bool { return s.Name == "plex.sync" })
			if index < 0 {
				t.Fatal("sync job not registered")
			}
			status := statuses[index]
			if status.State != tasks.Idle || status.Failures != attempt+1 {
				time.Sleep(time.Millisecond)
				continue
			}
			if failure := status.Failure; failure == nil || failure.Reason != "plex_unreachable" || failure.Subject != "plex" || failure.Params["error"] == "" {
				t.Fatalf("section failure: %v", failure)
			}
			if got := status.NextAt.Sub(status.FinishedAt); got != want*time.Minute {
				t.Errorf("after %d failures: %v", attempt+1, got)
			}
			break
		}
	}
}
