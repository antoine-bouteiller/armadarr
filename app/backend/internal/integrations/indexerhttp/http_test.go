package indexerhttp_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/byparr"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
)

func TestSiteResponse(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		headers http.Header
		body    string
		limit   int64
		failure indexerhttp.Failure
		retry   time.Duration
	}{
		{"at limit", 200, nil, "abc", 3, "", 0},
		{"over limit", 200, nil, "abcd", 3, indexerhttp.InvalidResponse, 0},
		{"challenge header", 403, http.Header{"Cf-Mitigated": {"challenge"}}, "", 3, indexerhttp.Blocked, 0},
		{"challenge page", 503, http.Header{"Server": {"cloudflare"}}, "<title>Just a moment...</title>", 64, indexerhttp.Blocked, 0},
		{"ordinary denial", 403, nil, "denied", 3, indexerhttp.Unauthorized, 0},
		{"retry later", 429, http.Header{"Retry-After": {"900"}}, "", 3, indexerhttp.RateLimited, 15 * time.Minute},
		{"service unavailable", 503, nil, "", 3, indexerhttp.Unreachable, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++
				for k, vals := range tc.headers {
					for _, v := range vals {
						w.Header().Add(k, v)
					}
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, nil)
			got, err := indexerhttp.Do(server.Client(), req, tc.limit)
			if tc.failure == "" {
				if err != nil || string(got) != tc.body {
					t.Fatalf("body=%q, err=%v", got, err)
				}
			} else {
				var failed *indexerhttp.Error
				if !errors.As(err, &failed) || failed.Failure != tc.failure || failed.RetryAfter != tc.retry {
					t.Fatalf("error=%#v, want %s retry %v", err, tc.failure, tc.retry)
				}
			}
			if calls != 1 {
				t.Fatalf("site received %d requests", calls)
			}
		})
	}
}

func TestCancellationIsPreserved(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://example.invalid/?apikey=must-not-appear", nil)
	_, err := indexerhttp.Do(http.DefaultClient, req, 512)
	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "must-not-appear") {
		t.Fatalf("error=%v", err)
	}
}

func TestConfiguredURL(t *testing.T) {
	for _, raw := range []string{"/relative", "ftp://example.org", "https://user:secret@example.org", "http://example.org/?ApiKeY=secret", "https://example.org/?%61pikey=key", "https://example.org/?q=oops;apikey=secret", "https://example.org/#fragment", "https://:80/feed"} {
		if _, err := indexerhttp.URL(raw); err == nil {
			t.Errorf("accepted invalid configured URL %q", raw)
		}
	}
	if u, err := indexerhttp.URL("http://localhost:9696/feed?q=1"); err != nil || u.Query().Get("q") != "1" {
		t.Fatalf("valid feed: %v, %v", u, err)
	}
}

func TestInfoHash(t *testing.T) {
	h := strings.Repeat("Ab", 20)
	for raw, want := range map[string]string{h: strings.ToLower(h), " " + h + " ": strings.ToLower(h), "invalid": "", strings.Repeat("z", 40): "", strings.Repeat("ab", 21): ""} {
		if got := indexerhttp.Hash(raw); got != want {
			t.Errorf("Hash(%q)=%q, want %q", raw, got, want)
		}
	}
}

type failingTransport struct{ err error }

func (f failingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

func TestUnsolvedChallengeIsBlocked(t *testing.T) {
	client := &http.Client{Transport: failingTransport{fmt.Errorf("%w: solver answered 500", byparr.ErrBlocked)}}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.invalid/", nil)
	_, err := indexerhttp.Do(client, req, 512)
	var failed *indexerhttp.Error
	if !errors.As(err, &failed) || failed.Failure != indexerhttp.Blocked {
		t.Fatalf("error = %#v, want blocked", err)
	}
}

func TestTransportFailureIsUnreachable(t *testing.T) {
	client := &http.Client{Transport: failingTransport{errors.New("connection refused")}}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.invalid/", nil)
	_, err := indexerhttp.Do(client, req, 512)
	var failed *indexerhttp.Error
	if !errors.As(err, &failed) || failed.Failure != indexerhttp.Unreachable {
		t.Fatalf("error = %#v, want unreachable", err)
	}
}

func TestChallengeKeepsTheSiteRetryDelay(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cf-Mitigated", "challenge")
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer site.Close()
	solver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusRequestTimeout) }))
	defer solver.Close()
	for name, endpoint := range map[string]string{"without Byparr": "", "unsolved": solver.URL} {
		t.Run(name, func(t *testing.T) {
			client := &http.Client{Transport: byparr.NewTransport(nil, endpoint, time.Minute)}
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, site.URL, nil)
			_, err := indexerhttp.Do(client, req, 512)
			var failed *indexerhttp.Error
			if !errors.As(err, &failed) || failed.Failure != indexerhttp.Blocked || failed.RetryAfter != time.Hour {
				t.Fatalf("error = %#v, want blocked for an hour", err)
			}
		})
	}
}
