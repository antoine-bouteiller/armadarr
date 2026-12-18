package notifications

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func moviePool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := newPool(t)
	_, err := pool.Exec(t.Context(), `INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id) VALUES ('movie','Test',true,'[]','DVD',0,0,0,'test');
 INSERT INTO movies(tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at) VALUES (1,'Movie','movie','','en','en','/movies/movie','released',1,now());`)
	must(t, err)
	return pool
}

func grab(t *testing.T, pool *pgxpool.Pool, release string) {
	t.Helper()
	_, err := pool.Exec(t.Context(), `INSERT INTO history(occurred_at,event,movie_id,source_title,download_id,data) VALUES (now(),'grabbed',1,$1,$1,json_build_object('client_id',1,'quality','DVD','indexer_name',$1::text,'client_name','Client','origin','manual')::text)`, release)
	must(t, err)
}

func issuesIn(t *testing.T, pool *pgxpool.Pool) []tasks.StoredIssue {
	t.Helper()
	issues, err := tasks.NewStore(pool).ListIssues(t.Context(), true)
	must(t, err)
	return issues
}

func TestUnconfiguredPollSkipsOnlyPastHistoryAndClearsRefusal(t *testing.T) {
	pool := moviePool(t)
	synctest.Test(t, func(t *testing.T) {
		store := tasks.NewStore(pool)
		must(t, store.Reporter("downloads.poller").Reconcile(t.Context(), "1", []tasks.Issue{{Subject: "seedbox", Reason: "client_unreachable"}}))
		must(t, store.Reporter("notifications.telegram").Reconcile(t.Context(), "send", []tasks.Issue{{Subject: "Telegram", Reason: "telegram_refused"}}))
		grab(t, pool, "past")
		stop := start(t, pool, nil)
		stop()
		if issues := issuesIn(t, pool); len(issues) != 1 || issues[0].Subject != "seedbox" || issues[0].NotifiedAt != nil {
			t.Fatalf("issues after disabled poll: %+v", issues)
		}
		grab(t, pool, "current")
		chat := new(chat)
		defer start(t, pool, chat.client())()
		if want := []string{"⚠️ Download clients ·  is unreachable: \nseedbox", "⬇️ Grabbed Movie\nQuality: DVD\nIndexer: current"}; !slices.Equal(chat.texts(), want) {
			t.Fatalf("sent %q, want %q", chat.texts(), want)
		}
	})
}

func TestFailedGrabsStayPendingUntilAccepted(t *testing.T) {
	pool := moviePool(t)
	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		original := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
		defer slog.SetDefault(original)
		chat := new(chat)
		grab(t, pool, "first")
		grab(t, pool, "second")
		responses := []struct {
			status int
			body   string
		}{
			{502, "down"},
			{200, `{"ok":false}`},
			{401, fmt.Sprintf(`{"description":"bad token %s"}`, botToken)},
			{307, ""},
			{200, `{"ok":true}`},
			{502, "down"},
			{200, `{"ok":true}`},
		}
		chat.respond = func(_ *http.Request) *http.Response {
			if len(responses) == 0 {
				t.Errorf("unexpected send: %q", chat.texts())
				return reply(500, "")
			}
			next := responses[0]
			responses = responses[1:]
			resp := reply(next.status, next.body)
			if next.status == http.StatusTemporaryRedirect {
				resp.Header.Set("Location", "https://example.invalid/"+botToken)
			}
			return resp
		}
		defer start(t, pool, chat.client())()
		check := func(count int, wantRefusal bool) {
			t.Helper()
			var pending int
			must(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM history WHERE notified_at IS NULL`).Scan(&pending))
			if pending != count {
				t.Fatalf("pending=%d, want %d", pending, count)
			}
			issues := issuesIn(t, pool)
			if !wantRefusal {
				if len(issues) != 0 {
					t.Fatalf("issues = %+v, want none", issues)
				}
				return
			}
			if len(issues) != 1 {
				t.Fatalf("issues = %+v, want refusal", issues)
			}
			i := issues[0]
			if i.Subject != "Telegram" || i.Source != "notifications.telegram" || i.Reason != "telegram_refused" || i.Scope != "send" || i.Params["status"] != "401" || !strings.HasPrefix(i.Params["error"], "bad token ") || strings.Contains(fmt.Sprint(i), botToken) {
				t.Fatalf("unexpected or unsafe refusal: %+v", i)
			}
		}
		check(2, false)
		advance(30 * time.Second)
		check(2, false)
		advance(30 * time.Second)
		check(2, true)
		advance(30 * time.Second)
		check(2, true)
		advance(30 * time.Second)
		check(1, false)
		advance(30 * time.Second)
		check(0, false)
		advance(30 * time.Second)
		first := "⬇️ Grabbed Movie\nQuality: DVD\nIndexer: first"
		second := "⬇️ Grabbed Movie\nQuality: DVD\nIndexer: second"
		if want := []string{first, first, first, first, first, second, second}; !slices.Equal(chat.texts(), want) {
			t.Fatalf("attempts = %q, want %q", chat.texts(), want)
		}
		if strings.Contains(logs.String(), botToken) {
			t.Fatal("bot token in captured logs")
		}
	})
}

func TestChangedReasonDuringSendRemainsDue(t *testing.T) {
	pool := newPool(t)
	synctest.Test(t, func(t *testing.T) {
		reporter := tasks.NewStore(pool).Reporter("downloads.poller")
		report := func(reason tasks.IssueReason) {
			must(t, reporter.Reconcile(t.Context(), "7", []tasks.Issue{{Subject: "seedbox", Reason: reason}}))
		}
		report("client_unreachable")
		chat := new(chat)
		release := make(chan struct{})
		chat.respond = func(_ *http.Request) *http.Response { <-release; return reply(200, `{"ok":true}`) }
		stop := start(t, pool, chat.client())
		report("client_misconfigured")
		close(release)
		defer stop()
		synctest.Wait()
		advance(30 * time.Second)
		if want := []string{"⚠️ Download clients ·  is unreachable: \nseedbox", "⚠️ Download clients ·  is misconfigured: \nseedbox"}; !slices.Equal(chat.texts(), want) {
			t.Fatalf("sent %q, want %q", chat.texts(), want)
		}
	})
}

func TestRateLimitWaitsBeforeRetryingTheSameGrab(t *testing.T) {
	pool := moviePool(t)
	synctest.Test(t, func(t *testing.T) {
		grab(t, pool, "retry")
		grab(t, pool, "next")
		chat := new(chat)
		chat.respond = func(_ *http.Request) *http.Response {
			if len(chat.attempts) == 1 {
				return reply(429, `{"parameters":{"retry_after":2}}`)
			}
			return reply(200, `{"ok":true}`)
		}
		defer start(t, pool, chat.client())()
		advance(time.Second)
		var pending int
		must(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM history WHERE notified_at IS NULL`).Scan(&pending))
		if pending != 2 || len(chat.attempts) != 1 {
			t.Fatalf("during backoff: %d pending, %d attempts", pending, len(chat.attempts))
		}
		advance(29 * time.Second)
		if len(chat.attempts) != 3 || chat.attempts[1].at.Sub(chat.attempts[0].at) != 2*time.Second || chat.attempts[0].text != chat.attempts[1].text || !strings.HasSuffix(chat.attempts[2].text, "\nIndexer: next") {
			t.Fatalf("wrong retry: %+v", chat.attempts)
		}
	})
}

func TestQueuedIssueDismissedDuringEarlierSendIsNotSent(t *testing.T) {
	pool := newPool(t)
	synctest.Test(t, func(t *testing.T) {
		store := tasks.NewStore(pool)
		reporter := store.Reporter("downloads.poller")
		must(t, reporter.Reconcile(t.Context(), "1", []tasks.Issue{{Subject: "first", Reason: "client_unreachable"}}))
		time.Sleep(time.Minute)
		must(t, reporter.Reconcile(t.Context(), "2", []tasks.Issue{{Subject: "later", Reason: "client_unreachable"}}))
		queued := issuesIn(t, pool)[0]
		chat := new(chat)
		release := make(chan struct{})
		chat.respond = func(_ *http.Request) *http.Response { <-release; return reply(200, `{"ok":true}`) }
		stop := start(t, pool, chat.client())
		err := store.DismissIssue(t.Context(), queued.ID)
		close(release)
		defer stop()
		must(t, err)
		synctest.Wait()
		if want := []string{"⚠️ Download clients ·  is unreachable: \nfirst"}; !slices.Equal(chat.texts(), want) {
			t.Fatalf("sent %q, want %q", chat.texts(), want)
		}
		if later := issuesIn(t, pool)[0]; later.NotifiedAt != nil {
			t.Fatal("marked the dismissed issue as delivered")
		}
	})
}

func TestInterruptedRefusalClearKeepsAcceptedGrabRetriable(t *testing.T) {
	pool := moviePool(t)
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		grab(t, pool, "retry")
		chat := new(chat)
		chat.respond = func(_ *http.Request) *http.Response {
			if len(chat.attempts) == 1 {
				return reply(401, `{"description":"Unauthorized"}`)
			}
			return reply(200, `{"ok":true}`)
		}
		stop := start(t, pool, chat.client())
		_, err := pool.Exec(ctx, `CREATE FUNCTION fail_clear() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'cannot clear refusal'; END $$; CREATE TRIGGER fail_clear BEFORE DELETE ON issues FOR EACH ROW EXECUTE FUNCTION fail_clear();`)
		must(t, err)
		advance(30 * time.Second)
		stop()
		_, err = pool.Exec(ctx, `DROP TRIGGER fail_clear ON issues`)
		must(t, err)
		defer start(t, pool, chat.client())()
		if len(chat.attempts) != 3 || len(issuesIn(t, pool)) != 0 {
			t.Fatalf("after restart attempts=%d, issues=%+v", len(chat.attempts), issuesIn(t, pool))
		}
	})
}

func reportMissingSubtitle(t *testing.T, pool *pgxpool.Pool, language, alert string) {
	t.Helper()
	must(t, tasks.NewStore(pool).Reporter("subtitles.search").Reconcile(t.Context(), "movie/1", []tasks.Issue{{
		Subject: "/movies/Movie/Movie.mkv", Reason: "missing_subtitle",
		Params: map[string]string{"tmdb_id": "1", "media_file_id": "1", "language": language, "alert": alert},
	}}))
}

func TestMissingSubtitleIsSentOnlyOnceAlertIsEnabled(t *testing.T) {
	const day = 24 * time.Hour
	pool := newPool(t)
	synctest.Test(t, func(t *testing.T) {
		reportMissingSubtitle(t, pool, "fr", "false")
		chat := new(chat)
		defer start(t, pool, chat.client())()
		advance(4 * day)
		if len(chat.attempts) != 0 {
			t.Fatalf("sent %q before the alert", chat.texts())
		}
		reportMissingSubtitle(t, pool, "fr", "true")
		advance(30 * time.Second)
		advance(30 * time.Second)
		advance(3 * day)
		want := []string{
			"⚠️ Subtitle search · No fr subtitle found for this video.\n/movies/Movie/Movie.mkv",
			"⏰ Still open after 7 days · Subtitle search · No fr subtitle found for this video.\n/movies/Movie/Movie.mkv",
		}
		if !slices.Equal(chat.texts(), want) {
			t.Fatalf("sent %q, want %q", chat.texts(), want)
		}
	})
}

func TestQueuedMissingSubtitleWithAlertDisabledDuringEarlierSendIsNotSent(t *testing.T) {
	pool := newPool(t)
	synctest.Test(t, func(t *testing.T) {
		must(t, tasks.NewStore(pool).Reporter("downloads.poller").Reconcile(t.Context(), "1", []tasks.Issue{{Subject: "first", Reason: "client_unreachable"}}))
		time.Sleep(time.Minute)
		reportMissingSubtitle(t, pool, "fr", "true")
		chat := new(chat)
		release := make(chan struct{})
		chat.respond = func(_ *http.Request) *http.Response { <-release; return reply(200, `{"ok":true}`) }
		stop := start(t, pool, chat.client())
		reportMissingSubtitle(t, pool, "fr", "false")
		close(release)
		defer stop()
		synctest.Wait()
		if want := []string{"⚠️ Download clients ·  is unreachable: \nfirst"}; !slices.Equal(chat.texts(), want) {
			t.Fatalf("sent %q, want %q", chat.texts(), want)
		}
		for _, issue := range issuesIn(t, pool) {
			if issue.Source == "subtitles.search" && issue.NotifiedAt != nil {
				t.Fatal("marked the silenced issue as delivered")
			}
		}
	})
}

func TestQueuedMissingSubtitleIsRenderedFromItsCurrentParams(t *testing.T) {
	pool := newPool(t)
	synctest.Test(t, func(t *testing.T) {
		must(t, tasks.NewStore(pool).Reporter("downloads.poller").Reconcile(t.Context(), "1", []tasks.Issue{{Subject: "first", Reason: "client_unreachable"}}))
		time.Sleep(time.Minute)
		reportMissingSubtitle(t, pool, "fr", "true")
		chat := new(chat)
		release := make(chan struct{})
		chat.respond = func(_ *http.Request) *http.Response { <-release; return reply(200, `{"ok":true}`) }
		stop := start(t, pool, chat.client())
		reportMissingSubtitle(t, pool, "es", "true")
		close(release)
		defer stop()
		synctest.Wait()
		want := []string{
			"⚠️ Download clients ·  is unreachable: \nfirst",
			"⚠️ Subtitle search · No es subtitle found for this video.\n/movies/Movie/Movie.mkv",
		}
		if !slices.Equal(chat.texts(), want) {
			t.Fatalf("sent %q, want %q", chat.texts(), want)
		}
	})
}
