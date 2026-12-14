package notifications

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/telegram"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.New(t))
	must(t, err)
	t.Cleanup(pool.Close)
	// A pgx pool cannot open connections both inside and outside a synctest bubble.
	first, err := pool.Acquire(t.Context())
	must(t, err)
	defer first.Release()
	second, err := pool.Acquire(t.Context())
	must(t, err)
	second.Release()
	return pool
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type attempt struct {
	text string
	at   time.Time
}
type chat struct {
	attempts []attempt
	respond  func(*http.Request) *http.Response
}

const botToken = "12345:private-token"

func (c *chat) client() *telegram.Client {
	return telegram.New(botToken, "chat", &http.Client{Transport: c})
}

func (c *chat) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	var msg struct{ Text string }
	if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
		return nil, err
	}
	c.attempts = append(c.attempts, attempt{msg.Text, time.Now()})
	if c.respond != nil {
		return c.respond(r), nil
	}
	return reply(200, `{"ok":true}`), nil
}

func reply(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func (c *chat) texts() []string {
	var out []string
	for _, msg := range c.attempts {
		out = append(out, msg.text)
	}
	return out
}

func start(t *testing.T, pool *pgxpool.Pool, client *telegram.Client) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); Run(ctx, pool, client) }()
	synctest.Wait()
	return func() { cancel(); <-done }
}
func advance(d time.Duration) { time.Sleep(d); synctest.Wait() }

func TestIssueReminderTrace(t *testing.T) {
	const day = 24 * time.Hour
	for _, tc := range []struct {
		name                                             string
		lastDay, dismiss, restore, change, stop, restart int
		sends, ages                                      []int
	}{
		{name: "untouched", lastDay: 21, sends: []int{0, 3, 7, 14, 21}, ages: []int{0, 3, 7, 14, 21}},
		{name: "restored", lastDay: 14, dismiss: 1, restore: 9, sends: []int{0, 9, 14}, ages: []int{0, 9, 14}},
		{name: "offline", lastDay: 14, stop: 2, restart: 10, sends: []int{0, 10, 14}, ages: []int{0, 10, 14}},
		{name: "changed reason", lastDay: 14, change: 4, sends: []int{0, 3, 4, 7, 11}, ages: []int{0, 3, 0, 3, 7}},
		{name: "dismissed", lastDay: 21, dismiss: 1, sends: []int{0}, ages: []int{0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool := newPool(t)
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				store := tasks.NewStore(pool)
				reporter := store.Reporter("downloads.poller")
				issue := tasks.Issue{Reason: "client_unreachable", Subject: "7", Params: map[string]string{"name": "seedbox", "error": "timeout"}}
				must(t, reporter.Reconcile(ctx, "7", []tasks.Issue{issue}))
				issues, err := store.ListIssues(ctx, false)
				must(t, err)
				id := issues[0].ID
				chat := new(chat)
				epoch := time.Now()
				stop := start(t, pool, chat.client())
				defer func() { stop() }()
				for d := 1; d <= tc.lastDay; d++ {
					advance(day)
					switch d {
					case tc.dismiss:
						must(t, store.DismissIssue(ctx, id))
					case tc.restore:
						must(t, store.RestoreIssue(ctx, id))
					case tc.change:
						issue.Reason = "client_misconfigured"
						must(t, reporter.Reconcile(ctx, "7", []tasks.Issue{issue}))
					case tc.stop:
						stop()
					case tc.restart:
						stop = start(t, pool, chat.client())
					}
				}
				var days []int
				for _, a := range chat.attempts {
					days = append(days, int(a.at.Sub(epoch)/day))
				}
				if !slices.Equal(days, tc.sends) {
					t.Fatalf("message days = %v, want %v", days, tc.sends)
				}
				for i, age := range tc.ages {
					text := "unreachable"
					if tc.change != 0 && tc.sends[i] >= tc.change {
						text = "misconfigured"
					}
					prefix := "⚠️ "
					if age != 0 {
						prefix = fmt.Sprintf("⏰ Still open after %d days · ", age)
					}
					if want := prefix + "Download clients · seedbox is " + text + ": timeout\n7"; chat.attempts[i].text != want {
						t.Fatalf("day %d: got %q, want %q", tc.sends[i], chat.attempts[i].text, want)
					}
				}
			})
		})
	}
}
