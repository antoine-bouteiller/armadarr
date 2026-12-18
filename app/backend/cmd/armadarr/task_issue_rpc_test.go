package main

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/auth"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/titlelabel"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/server"
	issueservice "github.com/antoine-bouteiller/armadarr/app/backend/internal/services/issues"
	taskservice "github.com/antoine-bouteiller/armadarr/app/backend/internal/services/tasks"
)

func startJob(t *testing.T, runJob func(context.Context, *tasks.Report) error) (*connect.Client, *tasks.Handle) {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(t.Context(), `
		ALTER TYPE task_name ADD VALUE 'test_job';
		ALTER TYPE issue_source ADD VALUE 'test_job';
		ALTER TYPE issue_reason ADD VALUE 'test_failure';
	`); err != nil {
		t.Fatal(err)
	}
	store := tasks.NewStore(pool)
	manager := tasks.NewManager(store)
	handle := manager.Register(tasks.Job{
		Name: "test_job", Schedule: "0 0 * * *",
		Backoff: func(int) time.Duration { return time.Hour }, Run: runJob,
	})
	services := []server.Service{taskservice.New(manager).Register, issueservice.New(store, titlelabel.NewResolver(pool)).Register}
	httpServer := httptest.NewServer(server.Private(nil, auth.Dev(), services))
	t.Cleanup(httpServer.Close)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- manager.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("task manager: %v", err)
		}
	})
	return connect.NewClient(connecthttp.NewTransport(httpServer.Client(), httpServer.URL+"/api")), handle
}

func TestListTasksShowsLastFailureAndRunTaskRequestsTheJob(t *testing.T) {
	runs := make(chan struct{}, 2)
	client, _ := startJob(t, func(ctx context.Context, _ *tasks.Report) error {
		select {
		case runs <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
		return &tasks.Failure{Reason: "test_failure", Subject: "fixture", Message: "test job failed", Params: map[string]string{"error": "test job failed"}}
	})
	api := armadarrv1connect.NewTaskServiceClient(client)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	select {
	case <-runs:
	case <-ctx.Done():
		t.Fatal("job did not run at startup")
	}
	var task *pb.Task
	for ctx.Err() == nil {
		response, err := api.ListTasks(ctx, &pb.ListTasksRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if len(response.GetTasks()) != 1 {
			t.Fatalf("tasks = %v, want one task", response.GetTasks())
		}
		task = response.GetTasks()[0]
		if task.GetFinishedAt() != nil && task.GetState() == pb.TaskState_TASK_STATE_IDLE {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if task.GetName() != "test_job" || task.GetState() != pb.TaskState_TASK_STATE_IDLE || task.GetFailures() != 1 ||
		task.GetStartedAt() == nil || task.GetFinishedAt() == nil || task.GetNextAt() == nil ||
		task.GetFinishedAt().AsTime().Before(task.GetStartedAt().AsTime()) ||
		task.GetNextAt().AsTime().Sub(task.GetFinishedAt().AsTime()) != time.Hour {
		t.Fatalf("unexpected last run: %v", task)
	}
	failure := task.GetFailure()
	if failure.GetSource() != "test_job" || failure.GetScope() != "run" || failure.GetSubject() != "fixture" ||
		failure.GetReason() != "test_failure" || failure.GetParams()["error"] != "test job failed" {
		t.Fatalf("unexpected job failure: %v", failure)
	}
	if _, err := api.RunTask(ctx, &pb.RunTaskRequest{Name: "unknown"}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("unknown job: %v, want NotFound", err)
	}
	if _, err := api.RunTask(ctx, &pb.RunTaskRequest{Name: "test_job"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-runs:
	case <-ctx.Done():
		t.Fatal("requested job did not run")
	}
}

func TestIssueRPCsDismissRestoreAndRejectAnIssueClearedByItsJob(t *testing.T) {
	results := make(chan error, 2)
	current := []tasks.Issue{{Subject: "folder", Reason: "test_failure", Params: map[string]string{"detail": "needs attention"}}}
	client, handle := startJob(t, func(ctx context.Context, report *tasks.Report) error {
		err := report.Reconcile(ctx, "test_scope", current)
		current = nil
		select {
		case results <- err:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	api := armadarrv1connect.NewIssueServiceClient(client)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	waitForReconcile := func() {
		t.Helper()
		select {
		case err := <-results:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal("job did not reconcile issues")
		}
	}
	list := func(includeDismissed bool) []*pb.Issue {
		t.Helper()
		response, err := api.ListIssues(ctx, &pb.ListIssuesRequest{IncludeDismissed: includeDismissed})
		if err != nil {
			t.Fatal(err)
		}
		return response.GetIssues()
	}
	waitForReconcile()
	issues := list(false)
	if len(issues) != 1 || issues[0].GetParams()["detail"] != "needs attention" || issues[0].GetFirstSeenAt() == nil ||
		issues[0].GetSubject() != "folder" || issues[0].GetScope() != "test_scope" || issues[0].GetDismissedAt() != nil {
		t.Fatalf("unexpected reconciled issue: %v", issues)
	}
	id := issues[0].GetId()
	if _, err := api.DismissIssue(ctx, &pb.DismissIssueRequest{Id: id}); err != nil {
		t.Fatal(err)
	}
	if issues := list(false); len(issues) != 0 {
		t.Fatalf("dismissed issue was still listed: %v", issues)
	}
	if issues := list(true); len(issues) != 1 || issues[0].GetId() != id || issues[0].GetDismissedAt() == nil {
		t.Fatalf("expected the issue with its dismissal timestamp: %v", issues)
	}
	if _, err := api.RestoreIssue(ctx, &pb.RestoreIssueRequest{Id: id}); err != nil {
		t.Fatal(err)
	}
	if issues := list(false); len(issues) != 1 || issues[0].GetId() != id || issues[0].GetDismissedAt() != nil {
		t.Fatalf("expected the restored issue: %v", issues)
	}
	handle.Request()
	waitForReconcile()
	if _, err := api.DismissIssue(ctx, &pb.DismissIssueRequest{Id: id}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("dismiss cleared issue: %v, want NotFound", err)
	}
	if _, err := api.RestoreIssue(ctx, &pb.RestoreIssueRequest{Id: id}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("restore cleared issue: %v, want NotFound", err)
	}
	for _, id := range []int32{0, 999} {
		if _, err := api.DismissIssue(ctx, &pb.DismissIssueRequest{Id: id}); connect.CodeOf(err) != connect.CodeNotFound {
			t.Errorf("DismissIssue(%d) = %v, want NotFound", id, err)
		}
		if _, err := api.RestoreIssue(ctx, &pb.RestoreIssueRequest{Id: id}); connect.CodeOf(err) != connect.CodeNotFound {
			t.Errorf("RestoreIssue(%d) = %v, want NotFound", id, err)
		}
	}
}
