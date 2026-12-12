package byparr_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/byparr"
)

const (
	clearance = "cf-clearance-token"
	userAgent = "Mozilla/5.0 (Byparr test)"
)

// solver is a stub Byparr instance that records the commands it receives.
type solver struct {
	*httptest.Server
	mu       sync.Mutex
	commands []map[string]any
}

func newSolver(t *testing.T, reply func(w http.ResponseWriter, r *http.Request)) *solver {
	t.Helper()
	stub := &solver{}
	stub.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(raw))
		var command map[string]any
		if r.Method != http.MethodPost || r.URL.Path != "/v1" || json.Unmarshal(raw, &command) != nil {
			t.Errorf("solver received %s %s", r.Method, r.URL.Path)
		}
		stub.mu.Lock()
		stub.commands = append(stub.commands, command)
		stub.mu.Unlock()
		reply(w, r)
	}))
	t.Cleanup(stub.Close)
	return stub
}

func (s *solver) calls() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]map[string]any(nil), s.commands...)
}

// solved answers with a page at the requested URL.
func solved(cookies ...map[string]any) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		var command struct{ URL string }
		_ = json.NewDecoder(r.Body).Decode(&command)
		answer(w, command.URL, cookies...)
	}
}

func answer(w http.ResponseWriter, finalURL string, cookies ...map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":  "ok",
		"message": "",
		"solution": map[string]any{
			"url":    finalURL,
			"status": 200,
			"headers": map[string]any{
				"content-encoding":  "br",
				"content-length":    "9999",
				"transfer-encoding": "chunked",
				"x-site":            "kept",
				"x-structured":      map[string]any{"ignored": true},
			},
			"response":    "solved page",
			"contentType": "text/html; charset=utf-8",
			"cookies":     cookies,
			"userAgent":   userAgent,
		},
	})
}

func clearanceCookie(host string) map[string]any {
	return map[string]any{"name": "cf_clearance", "value": clearance, "domain": host, "path": "/", "expires": -1, "httpOnly": true, "secure": false}
}

// challengedSite challenges every request that does not carry the solved cookie and user agent.
func challengedSite(t *testing.T) (*httptest.Server, *[]*http.Request) {
	t.Helper()
	var mu sync.Mutex
	var seen []*http.Request
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Clone(context.Background()))
		mu.Unlock()
		cookie, err := r.Cookie("cf_clearance")
		if err == nil && cookie.Value == clearance && r.UserAgent() == userAgent {
			_, _ = io.WriteString(w, "direct page")
			return
		}
		w.Header().Set("Cf-Mitigated", "challenge")
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(site.Close)
	return site, &seen
}

// fetched is a read response whose body is already closed.
type fetched struct {
	StatusCode    int
	Header        http.Header
	ContentLength int64
}

func get(t *testing.T, client *http.Client, url string) (fetched, string, error) {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	return send(t, client, req)
}

func send(t *testing.T, client *http.Client, req *http.Request) (fetched, string, error) {
	t.Helper()
	resp, err := client.Do(req)
	if err != nil {
		return fetched{}, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return fetched{resp.StatusCode, resp.Header, resp.ContentLength}, string(body), nil
}

func TestChallengedGetReturnsSolvedPageThenGoesDirectWithItsSession(t *testing.T) {
	site, seen := challengedSite(t)
	stub := newSolver(t, solved(clearanceCookie("127.0.0.1")))
	client := &http.Client{Transport: byparr.NewTransport(nil, stub.URL, 35*time.Second)}

	resp, body, err := get(t, client, site.URL+"/search?q=dune")
	if err != nil || body != "solved page" || resp.StatusCode != http.StatusOK {
		t.Fatalf("first GET = %v, %q, %v", resp, body, err)
	}
	if resp.Header.Get("X-Site") != "kept" || resp.Header.Get("Content-Type") != "text/html; charset=utf-8" {
		t.Errorf("solved headers = %v", resp.Header)
	}
	if resp.Header.Get("Content-Encoding") != "" || resp.Header.Get("Transfer-Encoding") != "" || resp.Header.Get("Content-Length") != "" || resp.ContentLength != int64(len("solved page")) {
		t.Errorf("solved response kept the original framing: %v, length %d", resp.Header, resp.ContentLength)
	}
	calls := stub.calls()
	want := map[string]any{"cmd": "request.get", "url": site.URL + "/search?q=dune", "maxTimeout": 35000.0, "returnOnlyCookies": false}
	if len(calls) != 1 || len(calls[0]) != len(want) {
		t.Fatalf("solver commands = %v", calls)
	}
	for key, value := range want {
		if calls[0][key] != value {
			t.Errorf("solver command %s = %v, want %v", key, calls[0][key], value)
		}
	}

	_, body, err = get(t, client, site.URL+"/next")
	if err != nil || body != "direct page" {
		t.Fatalf("second GET = %q, %v", body, err)
	}
	if len(stub.calls()) != 1 || len(*seen) != 2 {
		t.Fatalf("second GET used the solver: %d solver calls, %d site requests", len(stub.calls()), len(*seen))
	}
}

func TestChallengedPostIsBlockedWithoutCallingTheSolver(t *testing.T) {
	site, _ := challengedSite(t)
	stub := newSolver(t, solved())
	client := &http.Client{Transport: byparr.NewTransport(nil, stub.URL, time.Minute)}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, site.URL, strings.NewReader("q=dune"))
	_, _, err := send(t, client, req)
	if !errors.Is(err, byparr.ErrBlocked) || len(stub.calls()) != 0 {
		t.Fatalf("POST error = %v, solver calls = %d", err, len(stub.calls()))
	}
}

func TestUnusableSolverResponsesAreBlocked(t *testing.T) {
	for name, reply := range map[string]func(http.ResponseWriter, *http.Request){
		"timeout status": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusRequestTimeout) },
		"invalid JSON":   func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "{not json") },
		"error status": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"status":"error","message":"Invalid request","solution":{"url":"x","status":500,"response":"page"}}`)
		},
		"no solution": func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"status":"ok"}`) },
		"no page": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"status":"ok","solution":{"url":"x","status":200,"response":""}}`)
		},
		"trailing data": func(w http.ResponseWriter, r *http.Request) {
			solved()(w, r)
			_, _ = io.WriteString(w, "junk")
		},
		"no status": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"status":"ok","solution":{"url":"x","response":"page"}}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			site, _ := challengedSite(t)
			stub := newSolver(t, reply)
			client := &http.Client{Transport: byparr.NewTransport(nil, stub.URL, time.Minute)}
			_, _, err := get(t, client, site.URL)
			if !errors.Is(err, byparr.ErrBlocked) || len(stub.calls()) != 1 {
				t.Fatalf("error = %v, solver calls = %d", err, len(stub.calls()))
			}
		})
	}
}

func TestUnreachableSolverIsBlocked(t *testing.T) {
	site, _ := challengedSite(t)
	stub := newSolver(t, solved())
	stub.Close()
	client := &http.Client{Transport: byparr.NewTransport(nil, stub.URL, time.Minute)}
	if _, _, err := get(t, client, site.URL); !errors.Is(err, byparr.ErrBlocked) {
		t.Fatalf("error = %v", err)
	}
}

func TestWithoutAnEndpointOnlyChallengesAreBlocked(t *testing.T) {
	site, _ := challengedSite(t)
	open := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "listing") }))
	t.Cleanup(open.Close)
	client := &http.Client{Transport: byparr.NewTransport(nil, "", 50*time.Second)}
	if _, body, err := get(t, client, open.URL); err != nil || body != "listing" {
		t.Fatalf("unchallenged GET = %q, %v", body, err)
	}
	if _, _, err := get(t, client, site.URL); !errors.Is(err, byparr.ErrBlocked) {
		t.Fatalf("challenged GET error = %v", err)
	}
}

func TestDirectRequestsCarryABrowserUserAgent(t *testing.T) {
	var got string
	site := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.UserAgent() }))
	t.Cleanup(site.Close)
	client := &http.Client{Transport: byparr.NewTransport(nil, "", time.Minute)}
	if _, _, err := get(t, client, site.URL); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "Mozilla/5.0 ") {
		t.Errorf("User-Agent = %q, want a browser's", got)
	}
}

func TestOnlyCloudflareChallengesAreSolved(t *testing.T) {
	page := "<html><head><title>Just a moment...</title></head></html>"
	large := strings.Repeat("x", 200<<10) + page
	for _, tc := range []struct {
		name    string
		status  int
		headers map[string]string
		body    string
		solved  bool
	}{
		{"challenge header", http.StatusForbidden, map[string]string{"Cf-Mitigated": "challenge"}, "", true},
		{"challenge page", http.StatusServiceUnavailable, map[string]string{"Server": "cloudflare"}, page, true},
		{"page without Cloudflare", http.StatusForbidden, nil, page, false},
		{"Cloudflare denial", http.StatusForbidden, map[string]string{"Server": "cloudflare"}, "denied", false},
		{"title past the inspected prefix", http.StatusForbidden, map[string]string{"Server": "cloudflare"}, large, false},
		{"rate limit with challenge header", http.StatusTooManyRequests, map[string]string{"Cf-Mitigated": "challenge"}, "slow down", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				for k, v := range tc.headers {
					w.Header().Set(k, v)
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			t.Cleanup(site.Close)
			stub := newSolver(t, solved())
			client := &http.Client{Transport: byparr.NewTransport(nil, stub.URL, time.Minute)}
			resp, body, err := get(t, client, site.URL)
			if err != nil {
				t.Fatal(err)
			}
			if tc.solved {
				if body != "solved page" || len(stub.calls()) != 1 {
					t.Fatalf("body = %q, solver calls = %d", body, len(stub.calls()))
				}
				return
			}
			if resp.StatusCode != tc.status || body != tc.body || len(stub.calls()) != 0 {
				t.Fatalf("status = %d, body length %d of %d, solver calls = %d", resp.StatusCode, len(body), len(tc.body), len(stub.calls()))
			}
		})
	}
}

func TestSessionIsReplayedOnlyWithinCookieScopeOnTheSolvedHost(t *testing.T) {
	site, seen := challengedSite(t)
	other, otherSeen := challengedSite(t)
	stub := newSolver(t, solved(
		clearanceCookie("127.0.0.1"),
		map[string]any{"name": "expired", "value": "1", "domain": "127.0.0.1", "path": "/", "expires": float64(time.Now().Add(-time.Hour).Unix())},
		map[string]any{"name": "epoch", "value": "1", "domain": "127.0.0.1", "path": "/", "expires": 0},
		map[string]any{"name": "scoped", "value": "1", "domain": "127.0.0.1", "path": "/private", "expires": float64(time.Now().Add(time.Hour).Unix())},
	))
	client := &http.Client{Transport: byparr.NewTransport(nil, stub.URL, time.Minute)}
	if _, _, err := get(t, client, site.URL); err != nil {
		t.Fatal(err)
	}
	if _, body, err := get(t, client, site.URL+"/public"); err != nil || body != "direct page" {
		t.Fatalf("second GET = %q, %v", body, err)
	}
	replayed := (*seen)[1]
	if _, err := replayed.Cookie("expired"); err == nil {
		t.Error("expired cookie replayed")
	}
	if _, err := replayed.Cookie("epoch"); err == nil {
		t.Error("cookie that expired at the epoch replayed")
	}
	if _, err := replayed.Cookie("scoped"); err == nil {
		t.Error("cookie replayed outside its path")
	}

	if _, _, err := get(t, client, other.URL); err != nil {
		t.Fatal(err)
	}
	if first := (*otherSeen)[0]; len(first.Cookies()) != 0 || first.UserAgent() == userAgent {
		t.Fatalf("session replayed to another host: cookies %v, user agent %q", first.Cookies(), first.UserAgent())
	}
}

func TestCallerCancellationKeepsTheContextError(t *testing.T) {
	site, _ := challengedSite(t)
	entered := make(chan struct{}, 2)
	stub := newSolver(t, func(_ http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-r.Context().Done()
	})
	client := &http.Client{Transport: byparr.NewTransport(nil, stub.URL, time.Minute)}

	deadline, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(deadline, http.MethodGet, site.URL, nil)
	if _, _, err := send(t, client, req); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, byparr.ErrBlocked) {
		t.Fatalf("deadline error = %v", err)
	}
	<-entered

	canceled, cancelNow := context.WithCancel(t.Context())
	go func() {
		<-entered
		cancelNow()
	}()
	req, _ = http.NewRequestWithContext(canceled, http.MethodGet, site.URL, nil)
	if _, _, err := send(t, client, req); !errors.Is(err, context.Canceled) || errors.Is(err, byparr.ErrBlocked) {
		t.Fatalf("cancellation error = %v", err)
	}
}

func TestSolvedPageFromAnotherOriginIsBlocked(t *testing.T) {
	for name, origin := range map[string]func(site string) string{
		"other host":   func(string) string { return "http://elsewhere.example" },
		"other scheme": func(site string) string { return strings.Replace(site, "http://", "https://", 1) },
	} {
		t.Run(name, func(t *testing.T) {
			site, seen := challengedSite(t)
			stub := newSolver(t, func(w http.ResponseWriter, _ *http.Request) {
				answer(w, origin(site.URL)+"/landing", clearanceCookie("127.0.0.1"))
			})
			client := &http.Client{Transport: byparr.NewTransport(nil, stub.URL, time.Minute)}
			if _, _, err := get(t, client, site.URL); !errors.Is(err, byparr.ErrBlocked) {
				t.Fatalf("foreign page error = %v", err)
			}
			_, _, _ = get(t, client, site.URL)
			if len((*seen)[1].Cookies()) != 0 {
				t.Fatal("session of a foreign page replayed")
			}
		})
	}
}

func TestChallengePageIsDetectedBeforeTheBodyEnds(t *testing.T) {
	release := make(chan struct{})
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "cloudflare")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, "<title>Just a moment...</title>")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(site.Close)
	t.Cleanup(func() { close(release) })
	client := &http.Client{Transport: byparr.NewTransport(nil, "", time.Minute)}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, site.URL, nil)
	if _, _, err := send(t, client, req); !errors.Is(err, byparr.ErrBlocked) || ctx.Err() != nil {
		t.Fatalf("error = %v, context = %v", err, ctx.Err())
	}
}
