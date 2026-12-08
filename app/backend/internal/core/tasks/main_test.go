package tasks_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

func TestMain(m *testing.M) {
	// Schedules name local times, and the tests count hours from synctest's start at midnight UTC.
	time.Local = time.UTC
	dbtest.Main(m)
}

// newPool returns a pool on a migrated test database whose closed sets the test extends with its
// own values: jobs a, b, c, f, j and k, which are also issue sources, and the source p, which is
// not a job.
func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	extend := func(enum string, values ...string) {
		for _, value := range values {
			if _, err := pool.Exec(t.Context(), fmt.Sprintf("ALTER TYPE %s ADD VALUE '%s'", enum, value)); err != nil {
				t.Fatal(err)
			}
		}
	}
	jobs := []string{"a", "b", "c", "f", "j", "k"}
	extend("task_name", jobs...)
	extend("issue_source", append(jobs, "p")...)
	extend("issue_reason", "r1", "r2")
	return pool
}

// blockedBy reports whether a session in this test database is waiting on holder.
func blockedBy(t *testing.T, pool *pgxpool.Pool, holder uint32) bool {
	t.Helper()
	var waiting bool
	ok(t, pool.QueryRow(t.Context(), `SELECT EXISTS (
		SELECT FROM pg_stat_activity WHERE datname = current_database() AND $1 = ANY(pg_blocking_pids(pid))
	)`, int64(holder)).Scan(&waiting))
	return waiting
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func list(t *testing.T, store *tasks.Store, includeDismissed bool) []tasks.StoredIssue {
	t.Helper()
	issues, err := store.ListIssues(t.Context(), includeDismissed)
	ok(t, err)
	return issues
}

// subjects returns the subjects of issues in order.
func subjects(issues []tasks.StoredIssue) []string {
	var out []string
	for _, issue := range issues {
		out = append(out, issue.Subject)
	}
	return out
}

// keys returns "source/scope/subject" of each issue, sorted.
func keys(issues []tasks.StoredIssue) []string {
	var out []string
	for _, issue := range issues {
		out = append(out, strings.Join([]string{string(issue.Source), issue.Scope, issue.Subject}, "/"))
	}
	slices.Sort(out)
	return out
}

// bySubject returns the issues of one scope as the test lists them, keyed by subject.
func bySubject(issues []tasks.StoredIssue, scope string) map[string]tasks.StoredIssue {
	out := map[string]tasks.StoredIssue{}
	for _, issue := range issues {
		if issue.Scope == scope {
			out[issue.Subject] = issue
		}
	}
	return out
}

func idOf(t *testing.T, store *tasks.Store, subject string) int32 {
	t.Helper()
	for _, issue := range list(t, store, true) {
		if issue.Subject == subject {
			return issue.ID
		}
	}
	t.Fatalf("no issue %q", subject)
	return 0
}

// bySubjectList returns the issues of one scope in listed order.
func bySubjectList(issues []tasks.StoredIssue, scope string) []tasks.StoredIssue {
	return slices.DeleteFunc(slices.Clone(issues), func(issue tasks.StoredIssue) bool { return issue.Scope != scope })
}
