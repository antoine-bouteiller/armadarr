package indexers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
)

func driverWithSession(kind indexers.Kind, session stubSession) stubDriver {
	return stubDriver{kind: kind, media: []indexers.MediaKind{indexers.Movie, indexers.Series}, open: func(_, _ json.RawMessage, _ *http.Client) (indexers.Session, error) {
		return session, nil
	}}
}

func TestBackoffSkipsAutomaticAndRecentUntilAnExplicitCallRecovers(t *testing.T) {
	fixture := newIndexersFixture(t)
	row := fixture.enabled(t, indexers.Knaben)
	fixture.warmPool(t, 2)
	synctest.Test(t, func(t *testing.T) {
		attempts := 0
		domain := fixture.new(driverWithSession(indexers.Knaben, stubSession{search: func(context.Context, indexers.Query) ([]indexers.Release, error) {
			attempts++
			switch attempts {
			case 1:
				return nil, &indexers.Error{Failure: indexers.Unreachable}
			case 2:
				return nil, &indexers.Error{Failure: indexers.RateLimited, RetryAfter: 15 * time.Minute}
			default:
				return nil, nil
			}
		}}))
		q := indexers.Query{MediaKind: indexers.Movie}
		search := func(kind indexers.SearchKind) indexers.Outcome {
			t.Helper()
			result, err := domain.Search(t.Context(), kind, indexers.Regular, q)
			must(t, err)
			if len(result.Outcomes) != 1 {
				t.Fatalf("outcomes = %+v; want one for Knaben", result.Outcomes)
			}
			return result.Outcomes[0]
		}
		start := time.Now()
		if outcome := search(indexers.Automatic); outcome.Failure != indexers.Unreachable || outcome.Skipped {
			t.Fatalf("first failure outcome = %+v", outcome)
		}
		if until := fixture.config(t, domain, row.ID).BackoffUntil; !until.Equal(start.Add(5 * time.Minute)) {
			t.Fatalf("first backoff expires %v, want 5 minutes after %v", until, start)
		}
		fixture.expectIssue(t, row.ID, "", "")
		if outcome := search(indexers.Automatic); !outcome.Skipped || outcome.Failure != "" {
			t.Fatalf("automatic outcome during backoff = %+v", outcome)
		}
		sources, err := domain.RSSSources(t.Context())
		must(t, err)
		if !slices.Equal(sources, []indexers.RSSSource{{ID: row.ID, Priority: row.Priority}}) {
			t.Fatalf("RSS sources during backoff = %+v", sources)
		}
		if _, err := domain.Recent(t.Context(), row.ID); err == nil || fixture.callCount(t) != 1 {
			t.Fatalf("recent during backoff: err = %v, calls = %d; want skip without a record", err, fixture.callCount(t))
		}
		if outcome := search(indexers.Interactive); outcome.Failure != indexers.RateLimited || outcome.Skipped {
			t.Fatalf("interactive outcome = %+v", outcome)
		}
		if until := fixture.config(t, domain, row.ID).BackoffUntil; !until.Equal(start.Add(15 * time.Minute)) {
			t.Fatalf("rate-limited backoff expires %v, want Retry-After 15 minutes after %v", until, start)
		}
		fixture.expectIssue(t, row.ID, "indexer_failing", "rate_limited")
		time.Sleep(14 * time.Minute)
		if outcome := search(indexers.Automatic); !outcome.Skipped {
			t.Fatalf("automatic search did not respect Retry-After: %+v", outcome)
		}
		if outcome := search(indexers.Interactive); outcome.Failure != "" || outcome.Skipped {
			t.Fatalf("recovery outcome = %+v", outcome)
		}
		fixture.expectIssue(t, row.ID, "", "")
		if until := fixture.config(t, domain, row.ID).BackoffUntil; !until.IsZero() {
			t.Fatalf("recovered indexer still in backoff until %v", until)
		}
	})
}

func TestBackoffCapsAtSixHours(t *testing.T) {
	fixture := newIndexersFixture(t)
	row := fixture.enabled(t, indexers.Knaben)
	fixture.warmPool(t, 1)
	synctest.Test(t, func(t *testing.T) {
		domain := fixture.new(driverWithSession(indexers.Knaben, stubSession{recent: func(context.Context) ([]indexers.Release, error) {
			return nil, &indexers.Error{Failure: indexers.Unreachable}
		}}))
		for attempt := 1; attempt <= 9; attempt++ {
			started := time.Now()
			outcome, err := domain.Test(t.Context(), row.ID)
			must(t, err)
			if outcome.Failure != indexers.Unreachable || outcome.Skipped {
				t.Fatalf("failure %d outcome = %+v; want an attempted call", attempt, outcome)
			}
			if attempt < 7 {
				continue
			}
			want := 6 * time.Hour
			if attempt == 7 {
				want = 5*time.Hour + 20*time.Minute
			}
			if got := fixture.config(t, domain, row.ID).BackoffUntil.Sub(started); got != want {
				t.Errorf("backoff after failure %d = %v; want %v", attempt, got, want)
			}
		}
		// The automatic caller may retry at the cap, not at the next doubling interval.
		time.Sleep(6 * time.Hour)
		_, err := domain.Recent(t.Context(), row.ID)
		var siteErr *indexers.Error
		if !errors.As(err, &siteErr) || siteErr.Failure != indexers.Unreachable {
			t.Errorf("Recent at the cap = %v; want an attempted call", err)
		}
	})
}

func TestSearchRecentAndFetchShareRequestSpacing(t *testing.T) {
	fixture := newIndexersFixture(t)
	row := fixture.enabled(t, indexers.Knaben)
	fixture.warmPool(t, 2)
	synctest.Test(t, func(t *testing.T) {
		starts := make(chan time.Time, 3)
		deadline := time.Now().Add(time.Minute)
		enter := func(ctx context.Context) {
			starts <- time.Now()
			if actual, ok := ctx.Deadline(); !ok || !actual.Equal(deadline) {
				t.Errorf("deadline = %v, set = %t; want %v (including time queued)", actual, ok, deadline)
			}
			// A simultaneous request would start too early; time here is virtual.
			time.Sleep(time.Second)
		}
		driver := driverWithSession(indexers.Knaben, stubSession{
			search: func(ctx context.Context, _ indexers.Query) ([]indexers.Release, error) { enter(ctx); return nil, nil },
			recent: func(ctx context.Context) ([]indexers.Release, error) { enter(ctx); return nil, nil },
			fetch: func(ctx context.Context, _ indexers.Release) (indexers.Torrent, error) {
				enter(ctx)
				return indexers.Torrent{File: []byte("torrent")}, nil
			},
		})
		driver.interval = 2 * time.Second
		domain := fixture.new(driver)
		var wg sync.WaitGroup
		wg.Go(func() {
			if _, err := domain.Search(t.Context(), indexers.Automatic, indexers.Regular, indexers.Query{MediaKind: indexers.Movie}); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if _, err := domain.Recent(t.Context(), row.ID); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if _, err := domain.Fetch(t.Context(), indexers.Release{IndexerID: row.ID, TorrentURL: "https://example.test/file"}); err != nil {
				t.Error(err)
			}
		})
		wg.Wait()
		close(starts)
		var previous time.Time
		count := 0
		for startedAt := range starts {
			if !previous.IsZero() && startedAt.Sub(previous) < 2*time.Second {
				t.Errorf("consecutive requests started only %v apart", startedAt.Sub(previous))
			}
			previous = startedAt
			count++
		}
		if count != 3 {
			t.Fatalf("started %d stub requests; want 3", count)
		}
		var rssRows int
		must(t, fixture.pool.QueryRow(t.Context(), `SELECT count(*) FROM indexer_calls WHERE kind = 'rss' AND failure IS NULL AND result_count = 0`).Scan(&rssRows))
		if rssRows != 1 {
			t.Error("an empty RSS response did not record a successful poll with zero results")
		}
	})
}

func TestFetchBypassesMagnetsAndRecordsSanitizedFailures(t *testing.T) {
	fixture := newIndexersFixture(t)
	row := fixture.enabled(t, indexers.Knaben)
	previousLogger := slog.Default()
	var logs bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previousLogger) })
	const target = "https://example.test/download?passkey=k-secret"
	calls, opens := 0, 0
	driver := stubDriver{kind: indexers.Knaben, open: func(_, _ json.RawMessage, _ *http.Client) (indexers.Session, error) {
		opens++
		return stubSession{fetch: func(_ context.Context, release indexers.Release) (indexers.Torrent, error) {
			calls++
			if release.TorrentURL != target {
				t.Error("session did not receive the torrent URL")
			}
			switch calls {
			case 1:
				return indexers.Torrent{File: []byte("torrent")}, nil
			case 2:
				return indexers.Torrent{File: make([]byte, 9<<20)}, nil
			default:
				return indexers.Torrent{}, fmt.Errorf("driver wrapper: %w", &indexers.Error{Failure: indexers.Unauthorized, Err: errors.New(target)})
			}
		}}, nil
	}}
	domain := fixture.new(driver)
	const magnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"
	source := indexers.Release{IndexerID: row.ID, TorrentURL: target}
	known := source
	known.Magnet = magnet
	torrent, err := domain.Fetch(t.Context(), known)
	must(t, err)
	if torrent.Magnet != magnet || len(torrent.File) != 0 || opens != 0 || calls != 0 {
		t.Fatalf("magnet resolved to %+v with %d opens and %d calls", torrent, opens, calls)
	}
	torrent, err = domain.Fetch(t.Context(), source)
	must(t, err)
	if !bytes.Equal(torrent.File, []byte("torrent")) || torrent.Magnet != "" {
		t.Errorf("fetch result = %+v, want stub file", torrent)
	}
	for _, failure := range []indexers.Failure{indexers.InvalidResponse, indexers.Unauthorized} {
		_, err := domain.Fetch(t.Context(), source)
		var safe *indexers.Error
		if !errors.As(err, &safe) || safe.Failure != failure || errors.Unwrap(safe) != nil || strings.Contains(err.Error(), "k-secret") {
			t.Fatalf("fetch failure = %v; want %q with no underlying error", err, failure)
		}
	}
	var kinds []string
	must(t, fixture.pool.QueryRow(t.Context(), `SELECT array_agg(concat_ws('/', kind::text, query, coalesce(failure::text, 'ok'), (elapsed_ms IS NOT NULL)::text) ORDER BY id) FROM indexer_calls`).Scan(&kinds))
	want := []string{"grab//ok/false", "grab//ok/true", "grab//invalid_response/true", "grab//unauthorized/true"}
	if !slices.Equal(kinds, want) {
		t.Errorf("grab records = %v; want %v", kinds, want)
	}
	fixture.expectIssue(t, row.ID, "indexer_failing", "unauthorized")
	if strings.Contains(logs.String(), "k-secret") {
		t.Error("fetch logged a plaintext credential")
	}
}

func (fixture indexersFixture) expectIssue(t *testing.T, id int32, reason, failure string) {
	t.Helper()
	issues, err := fixture.issueStore.ListIssues(t.Context(), true)
	must(t, err)
	if reason == "" {
		if len(issues) != 0 {
			t.Fatalf("issues = %+v; want none", issues)
		}
		return
	}
	scope := strconv.Itoa(int(id))
	if len(issues) != 1 || issues[0].Source != "indexers.calls" || issues[0].Scope != scope || issues[0].Subject != scope ||
		string(issues[0].Reason) != reason || !strings.Contains(issues[0].Message, failure) || strings.Contains(issues[0].Message, "k-secret") {
		t.Fatalf("issues = %+v; want one %s issue for %s naming %s (without credentials)", issues, reason, scope, failure)
	}
}

func TestUnopenableSessionIsMisconfiguredWithoutARequest(t *testing.T) {
	for _, kind := range []indexers.Kind{indexers.Knaben, indexers.YggReborn} {
		t.Run(string(kind), func(t *testing.T) {
			fixture := newIndexersFixture(t)
			row := fixture.enabled(t, kind)
			if kind == indexers.YggReborn {
				_, err := fixture.pool.Exec(t.Context(), `UPDATE indexers SET secrets = 'v1:invalid' WHERE id = $1`, row.ID)
				must(t, err)
			}
			opens := 0
			domain := fixture.new(stubDriver{kind: kind, open: func(_, _ json.RawMessage, _ *http.Client) (indexers.Session, error) {
				opens++
				return nil, errors.New("cannot open: https://example.test/?passkey=k-secret")
			}})
			outcome, err := domain.Test(t.Context(), row.ID)
			must(t, err)
			if outcome.Failure != indexers.InvalidResponse || fixture.callCount(t) != 0 {
				t.Fatalf("unopenable session = %+v with %d rows; want invalid_response and no network call recorded", outcome, fixture.callCount(t))
			}
			if want := map[indexers.Kind]int{indexers.Knaben: 1, indexers.YggReborn: 0}[kind]; opens != want {
				t.Errorf("driver opened %d times; want %d", opens, want)
			}
			fixture.expectIssue(t, row.ID, "indexer_misconfigured", "invalid_response")
		})
	}
}

func TestDisablingOrDeletingWithAnInFlightFailureClearsHealth(t *testing.T) {
	for _, action := range []string{"disable", "delete"} {
		t.Run(action, func(t *testing.T) {
			fixture := newIndexersFixture(t)
			name := "Stub feed"
			row, err := fixture.store.Create(t.Context(), indexers.Change{Name: &name, Settings: json.RawMessage(`{"url":"https://example.test"}`)})
			must(t, err)
			enabled := true
			_, err = fixture.store.Update(t.Context(), row.ID, indexers.Change{Enabled: &enabled})
			must(t, err)
			fixture.warmPool(t, 2)
			synctest.Test(t, func(t *testing.T) {
				blocked := make(chan struct{})
				entered := make(chan struct{})
				attempts := 0
				domain := fixture.new(driverWithSession(indexers.Torznab, stubSession{recent: func(context.Context) ([]indexers.Release, error) {
					attempts++
					if attempts == 3 {
						close(entered)
						<-blocked
					}
					return nil, &indexers.Error{Failure: indexers.Blocked}
				}}))
				for range 2 {
					_, err := domain.Test(t.Context(), row.ID)
					must(t, err)
				}
				fixture.expectIssue(t, row.ID, "indexer_failing", "blocked")
				until := fixture.config(t, domain, row.ID).BackoffUntil
				_, err := domain.Fetch(t.Context(), indexers.Release{IndexerID: row.ID, Magnet: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"})
				must(t, err)
				if until.IsZero() || !fixture.config(t, domain, row.ID).BackoffUntil.Equal(until) {
					t.Error("grab of a known magnet changed the site's backoff")
				}
				fixture.expectIssue(t, row.ID, "indexer_failing", "blocked")
				callDone := make(chan error, 1)
				go func() {
					_, err := domain.Test(t.Context(), row.ID)
					callDone <- err
				}()
				synctest.Wait()
				select {
				case <-entered:
				default:
					close(blocked)
					t.Fatal("a Test in backoff did not call the driver")
				}
				changed := make(chan error, 1)
				go func() {
					if action == "delete" {
						changed <- domain.Delete(t.Context(), row.ID)
						return
					}
					disabled := false
					_, err := domain.Update(t.Context(), row.ID, indexers.Change{Enabled: &disabled})
					changed <- err
				}()
				synctest.Wait()
				close(blocked)
				must(t, <-callDone)
				must(t, <-changed)
				fixture.expectIssue(t, row.ID, "", "")
				if action == "delete" {
					if _, err := domain.Test(t.Context(), row.ID); !errors.Is(err, indexers.ErrNotFound) || fixture.callCount(t) != 0 {
						t.Errorf("deleted source can still be tested or retained its records: err=%v calls=%d", err, fixture.callCount(t))
					}
					return
				}
				if fixture.callCount(t) != 4 {
					t.Errorf("disabling changed call history count: %d", fixture.callCount(t))
				}
				_, err = domain.Update(t.Context(), row.ID, indexers.Change{Enabled: &enabled})
				must(t, err)
				if until := fixture.config(t, domain, row.ID).BackoffUntil; !until.IsZero() {
					t.Errorf("reenabled source inherited backoff until %v", until)
				}
			})
		})
	}
}

func TestQueuedCallDoesNotGetAFreshMinuteAfterASlowRequest(t *testing.T) {
	fixture := newIndexersFixture(t)
	row := fixture.enabled(t, indexers.Knaben)
	fixture.warmPool(t, 2)
	synctest.Test(t, func(t *testing.T) {
		var attempts int
		domain := fixture.new(driverWithSession(indexers.Knaben, stubSession{recent: func(ctx context.Context) ([]indexers.Release, error) {
			attempts++
			if attempts == 1 {
				time.Sleep(59 * time.Second)
				return nil, nil
			}
			if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) != time.Second {
				t.Error("queued request did not inherit a one-second deadline")
			}
			<-ctx.Done()
			return nil, ctx.Err()
		}}))
		first := make(chan error, 1)
		go func() {
			_, err := domain.Recent(t.Context(), row.ID)
			first <- err
		}()
		synctest.Wait()
		outcome, err := domain.Test(t.Context(), row.ID)
		must(t, err)
		must(t, <-first)
		if outcome.Failure != indexers.Unreachable || outcome.Elapsed != time.Second {
			t.Errorf("queued Test outcome = %+v; want unreachable after one second of I/O", outcome)
		}
	})
}
