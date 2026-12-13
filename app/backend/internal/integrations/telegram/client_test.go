package telegram_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/telegram"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	return f(req)
}

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
}

func TestSendPostsPlainTextToConfiguredChat(t *testing.T) {
	const text = "⚠️ <Film> & _extras_\nNew release"
	calls := 0
	client := telegram.New("123:fake-token", "-1001234567890", &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			if req.Method != http.MethodPost || req.URL.String() != "https://api.telegram.org/bot123:fake-token/sendMessage" {
				t.Errorf("unexpected sendMessage method or URL: %s %s", req.Method, req.URL)
			}
			if got := req.Header.Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", got)
			}
			var got map[string]string
			if err := json.NewDecoder(req.Body).Decode(&got); err != nil {
				t.Fatalf("decode request: %v", err)
			}
			if want := (map[string]string{"chat_id": "-1001234567890", "text": text}); !maps.Equal(got, want) {
				t.Errorf("request body = %v, want %v", got, want)
			}
			return response(http.StatusCreated, `{"ok":true,"error_code":401}`), nil
		}),
	})

	if err := client.Send(t.Context(), text); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if calls != 1 {
		t.Errorf("requests = %d, want 1", calls)
	}
}

func TestSendClassifiesRejectionByHTTPStatus(t *testing.T) {
	for _, tc := range []struct {
		name        string
		status      int
		body        string
		refusal     bool
		description string
	}{
		{name: "unauthorized", status: 401, body: `{"ok":true,"error_code":502,"description":"Unauthorized"}`, refusal: true, description: "Unauthorized"},
		{name: "malformed refusal", status: 404, body: `not JSON`, refusal: true},
		{name: "bad gateway", status: 502, body: `{"ok":true,"error_code":401}`},
		{name: "missing success flag", status: 200, body: `{"error_code":401}`},
		{name: "false success flag", status: 200, body: `{"ok":false}`},
		{name: "wrong success key", status: 200, body: `{"OK":true}`},
		{name: "non-boolean success flag", status: 200, body: `{"ok":"true"}`},
		{name: "malformed acceptance", status: 200, body: `{"ok":true} not JSON`},
		{name: "rate limit without retry", status: 429, body: `{"parameters":{}}`},
		{name: "rate limit with negative retry", status: 429, body: `{"parameters":{"retry_after":-2}}`},
		{name: "rate limit with duration overflow", status: 429, body: `{"parameters":{"retry_after":18446744074}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := telegram.New("123:fake-token", "-1001234567890", &http.Client{
				Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					calls++
					if calls > 1 {
						t.Fatal("send retried a non-retryable response")
					}
					return response(tc.status, tc.body), nil
				}),
			})

			err := client.Send(t.Context(), "message")
			if err == nil {
				t.Fatal("Send accepted a failed response")
			}
			var refusal *telegram.Refusal
			if errors.As(err, &refusal) != tc.refusal {
				t.Fatalf("Send error = %T %v, want refusal: %v", err, err, tc.refusal)
			}
			if tc.refusal && (refusal.Status != tc.status || refusal.Description != tc.description) {
				t.Errorf("refusal = %+v, want status %d and description %q", *refusal, tc.status, tc.description)
			}
			if calls != 1 {
				t.Errorf("requests = %d, want 1", calls)
			}
		})
	}
}

func TestSendRedactsCredentialsFromRefusal(t *testing.T) {
	const token = "123:fake/token"
	const escapedToken = "123:fake%2Ftoken"
	var endpoint string
	client := telegram.New(token, "chat", &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			endpoint = req.URL.String()
			description := "Unauthorized: " + token + " / " + token + " / " + escapedToken + " / " + endpoint
			body, _ := json.Marshal(map[string]string{"description": description})
			return response(http.StatusUnauthorized, string(body)), nil
		}),
	})

	err := client.Send(t.Context(), "message")
	var refusal *telegram.Refusal
	if !errors.As(err, &refusal) {
		t.Fatalf("Send = %v, want refusal", err)
	}
	if !strings.Contains(refusal.Description, "Unauthorized") {
		t.Errorf("refusal lost the provider's description: %q", refusal.Description)
	}
	for _, exposed := range []string{token, escapedToken, endpoint} {
		if strings.Contains(refusal.Description, exposed) || strings.Contains(fmt.Sprintf("%+v", err), exposed) {
			t.Errorf("refusal exposed %q: %+v, description %q", exposed, err, refusal.Description)
		}
	}
}

func TestSendRejectsRedirectWithoutExposingLocation(t *testing.T) {
	const token = "123:fake-token"
	for _, tc := range []struct{ name, location string }{
		{"valid", "https://elsewhere.example/redirect-location/" + token},
		{"malformed", "http://[bad/redirect-location/" + token},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := telegram.New(token, "chat", &http.Client{
				Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					calls++
					if calls > 1 {
						return response(http.StatusOK, `{"ok":true}`), nil
					}
					resp := response(http.StatusTemporaryRedirect, `{"description":"do not follow"}`)
					resp.Header = http.Header{"Location": {tc.location}}
					return resp, nil
				}),
			})

			err := client.Send(t.Context(), "message")
			var refusal *telegram.Refusal
			if err == nil || errors.As(err, &refusal) {
				t.Errorf("Send = %v, want non-refusal error", err)
			}
			if calls != 1 {
				t.Errorf("requests = %d, want 1", calls)
			}
			for _, exposed := range []string{token, "api.telegram.org", "redirect-location"} {
				if strings.Contains(fmt.Sprintf("%+v", err), exposed) {
					t.Errorf("redirect error exposed %q: %+v", exposed, err)
				}
			}
		})
	}
}

func TestSendRetriesRateLimitWithTheSameMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var attempts []time.Duration
		var firstBody string
		client := telegram.New("123:fake-token", "chat", &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				attempts = append(attempts, time.Since(start))
				body, err := io.ReadAll(req.Body)
				if err != nil {
					t.Fatalf("read request: %v", err)
				}
				if len(attempts) == 1 {
					firstBody = string(body)
				} else if string(body) != firstBody {
					t.Errorf("retry body = %q, want %q", body, firstBody)
				}
				switch len(attempts) {
				case 1:
					return response(http.StatusTooManyRequests, `{"error_code":401,"parameters":{"retry_after":2}}`), nil
				case 2:
					return response(http.StatusTooManyRequests, `{"parameters":{"retry_after":3}}`), nil
				default:
					return response(http.StatusOK, `{"ok":true}`), nil
				}
			}),
		})
		if err := client.Send(t.Context(), "same message"); err != nil {
			t.Fatalf("Send: %v", err)
		}
		if want := []time.Duration{0, 2 * time.Second, 5 * time.Second}; !slices.Equal(attempts, want) {
			t.Errorf("send times = %v, want %v", attempts, want)
		}
	})
}

func TestSendCancellationEndsRateLimitWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		start := time.Now()
		calls := 0
		client := telegram.New("123:fake-token", "chat", &http.Client{
			Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				calls++
				if calls > 1 {
					t.Fatal("send retried after cancellation")
				}
				return response(http.StatusTooManyRequests, `{"parameters":{"retry_after":2}}`), nil
			}),
		})
		timer := time.AfterFunc(time.Second, cancel)
		defer timer.Stop()
		if err := client.Send(ctx, "message"); !errors.Is(err, context.Canceled) {
			t.Errorf("Send = %v, want context.Canceled", err)
		}
		if got := time.Since(start); got != time.Second {
			t.Errorf("Send stopped after %v, want 1s", got)
		}
		if calls != 1 {
			t.Errorf("requests = %d, want 1", calls)
		}
	})
}

type readFunc func([]byte) (int, error)

func (f readFunc) Read(p []byte) (int, error) { return f(p) }

func TestSendTreatsFailedResponseBodyAsOutage(t *testing.T) {
	const token = "123:fake-token"
	client := telegram.New(token, "chat", &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusUnauthorized,
				Body: io.NopCloser(readFunc(func([]byte) (int, error) {
					return 0, fmt.Errorf("failed reading %s after redirect-location", req.URL)
				})),
			}, nil
		}),
	})
	err := client.Send(t.Context(), "message")
	var refusal *telegram.Refusal
	if err == nil || errors.As(err, &refusal) {
		t.Fatalf("Send = %v, want non-refusal error", err)
	}
	for _, exposed := range []string{token, "api.telegram.org", "redirect-location"} {
		if strings.Contains(fmt.Sprintf("%+v", err), exposed) {
			t.Errorf("body error exposed %q: %+v", exposed, err)
		}
	}
}

func TestSendAppliesASeparateTimeoutToEachAttempt(t *testing.T) {
	for _, stage := range []string{"before headers", "during body"} {
		t.Run(stage, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const token = "123:fake-token"
				start := time.Now()
				var attempts []time.Duration
				client := telegram.New(token, "chat", &http.Client{
					Timeout: 30 * time.Second,
					Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
						attempts = append(attempts, time.Since(start))
						if len(attempts) == 1 {
							time.Sleep(9 * time.Second)
							return response(http.StatusTooManyRequests, `{"parameters":{"retry_after":2}}`), nil
						}

						waitForTimeout := func() error {
							select {
							case <-req.Context().Done():
								return fmt.Errorf("private transport details: %s: %w", req.URL, req.Context().Err())
							case <-time.After(12 * time.Second):
								return errors.New("request context did not time out")
							}
						}
						if stage == "before headers" {
							return nil, waitForTimeout()
						}
						return &http.Response{
							StatusCode: http.StatusOK,
							Body:       io.NopCloser(readFunc(func([]byte) (int, error) { return 0, waitForTimeout() })),
						}, nil
					}),
				})
				err := client.Send(t.Context(), "message")
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("Send = %v, want context.DeadlineExceeded", err)
				}
				if got := time.Since(start); got != 21*time.Second {
					t.Errorf("Send stopped after %v, want 21s (9s + 2s backoff + 10s)", got)
				}
				if want := []time.Duration{0, 11 * time.Second}; !slices.Equal(attempts, want) {
					t.Errorf("send times = %v, want %v", attempts, want)
				}
				for _, exposed := range []string{token, "api.telegram.org", "private transport details"} {
					if strings.Contains(fmt.Sprintf("%+v", err), exposed) {
						t.Errorf("timeout error exposed %q: %+v", exposed, err)
					}
				}
			})
		})
	}
}
