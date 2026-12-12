package downloadclients

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

type pollReply struct {
	result chan error
	ctx    context.Context
}

func warmConcurrentPolls(t *testing.T, store *Store) {
	t.Helper()
	// The pool cannot create connections both inside and outside the synctest bubble.
	for range 2 {
		conn, err := store.pool.Acquire(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Release()
	}
}

func TestPollerIssuesNeedTwoFailuresAndClearOnRecoveryOrRemoval(t *testing.T) {
	for _, operation := range []string{"disable", "delete"} {
		t.Run(operation, func(t *testing.T) {
			store := newQueueTestStore(t)
			seedbox := createQueueTestClient(t, store, "Seedbox", true, nil)
			nas := createQueueTestClient(t, store, "NAS", true, nil)
			issueStore := tasks.NewStore(store.pool)
			warmConcurrentPolls(t, store)
			synctest.Test(t, func(t *testing.T) {
				seedboxPolls, nasPolls := make(chan pollReply, 1), make(chan pollReply, 1)
				driver := queueDriver{open: func(settings, _ json.RawMessage) (Session, error) {
					polls := nasPolls
					if string(settings) == string(seedbox.Settings) {
						polls = seedboxPolls
					}
					return queueSession{poll: func(ctx context.Context) ([]Item, error) {
						reply := pollReply{result: make(chan error, 1), ctx: ctx}
						polls <- reply
						select {
						case result := <-reply.result:
							return nil, result
						case <-ctx.Done():
							return nil, errors.New("transport stopped")
						}
					}}, nil
				}}
				queue := NewQueue(store, []Driver{driver}, issueStore.Reporter("downloads.poller"))
				ctx, cancel := context.WithCancel(t.Context())
				done := make(chan error, 1)
				go func() { done <- queue.Run(ctx) }()
				defer func() {
					cancel()
					if err := <-done; err != nil {
						t.Error(err)
					}
				}()
				synctest.Wait()

				failPoll := func(polls <-chan pollReply, message string) {
					t.Helper()
					select {
					case reply := <-polls:
						reply.result <- errors.New(message)
					default:
						t.Fatal("poll did not start")
					}
				}
				listIssues := func(want map[string]string) {
					t.Helper()
					listed, err := issueStore.ListIssues(t.Context(), false)
					if err != nil {
						t.Fatal(err)
					}
					got := make(map[string]string, len(listed))
					for _, issue := range listed {
						if issue.Source != "downloads.poller" || issue.Reason != "client_unreachable" || issue.Subject != issue.Scope {
							t.Fatalf("unexpected poller issue: %+v", issue)
						}
						got[issue.Scope] = issue.Params["name"] + ": " + issue.Params["error"]
					}
					if len(listed) != len(want) || !maps.Equal(got, want) {
						t.Fatalf("current issues = %v, want %v", got, want)
					}
				}
				failPoll(seedboxPolls, "connection refused")
				failPoll(nasPolls, "network outage")
				synctest.Wait()
				listIssues(nil)

				time.Sleep(2 * time.Second)
				synctest.Wait()
				failPoll(seedboxPolls, "connection refused")
				failPoll(nasPolls, "network outage")
				synctest.Wait()
				both := map[string]string{strconv.Itoa(int(seedbox.ID)): "Seedbox: connection refused", strconv.Itoa(int(nas.ID)): "NAS: network outage"}
				listIssues(both)

				time.Sleep(4 * time.Second)
				synctest.Wait()
				(<-seedboxPolls).result <- nil
				synctest.Wait()
				nasOnly := map[string]string{strconv.Itoa(int(nas.ID)): "NAS: network outage"}
				listIssues(nasOnly)

				for retry := range 2 {
					time.Sleep(2 * time.Second)
					synctest.Wait()
					failPoll(seedboxPolls, "connection refused")
					synctest.Wait()
					if retry == 0 {
						listIssues(nasOnly)
					}
				}
				listIssues(both)
				time.Sleep(4 * time.Second)
				synctest.Wait()
				inFlight := <-seedboxPolls
				if operation == "disable" {
					seedbox.Enabled = false
					queue.Start(seedbox)
				} else {
					queue.Stop(seedbox.ID)
				}
				if inFlight.ctx.Err() == nil {
					t.Fatal("the removed client's poll was not canceled")
				}
				listIssues(nasOnly)
			})
		})
	}
}

func TestRemovalClearsAnIssueAfterTheQueueHasStopped(t *testing.T) {
	store := newQueueTestStore(t)
	client := createQueueTestClient(t, store, "Off", false, nil)
	issues := tasks.NewStore(store.pool)
	reporter := issues.Reporter("downloads.poller")
	scope := strconv.Itoa(int(client.ID))
	if err := reporter.Reconcile(t.Context(), scope, []tasks.Issue{{
		Subject: scope, Reason: "client_misconfigured", Params: map[string]string{"name": "Off", "error": "credentials missing"},
	}}); err != nil {
		t.Fatal(err)
	}
	queue := NewQueue(store, nil, reporter)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- queue.Run(ctx) }()
	select {
	case <-queue.Ready():
	case <-ctx.Done():
		t.Fatal("queue did not start")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if listed, err := issues.ListIssues(t.Context(), true); err != nil || len(listed) != 1 {
		t.Fatalf("shutdown alone cleared the issue: listed %v, err %v", listed, err)
	}
	if err := store.Delete(t.Context(), client.ID); err != nil {
		t.Fatal(err)
	}
	queue.Stop(client.ID)
	if listed, err := issues.ListIssues(t.Context(), true); err != nil || len(listed) != 0 {
		t.Fatalf("removing the client left an issue: listed %v, err %v", listed, err)
	}
}
