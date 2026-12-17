package translate

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
)

func TestGoogleWebChecksEncodedURLBoundsBeforeSendingAnyCue(t *testing.T) {
	// An encoded slash takes three bytes.
	const endpointPrefix = "https://translate.google.com/m?q="
	const endpointSuffix = "&sl=fr&tl=en"
	const maxURL = 8192
	const available = maxURL - len(endpointPrefix) - len(endpointSuffix)
	atLimit := strings.Repeat("/", available/3) + strings.Repeat("A", available%3)
	for _, tc := range []struct {
		name, finalLine string
		wantCalls       int
	}{
		{"exact limit", atLimit, 2},
		{"one byte over on a later cue", atLimit + "A", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			chain, err := NewChain(Config{GoogleWebPriority: 1, Gemini: GeminiConfig{Priority: 2, Model: "test-model", APIKey: "test-key"}}, &http.Client{Transport: chainTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.URL.Host != "translate.google.com" {
					t.Fatalf("unexpected fallback to %s", req.URL.Host)
				}
				if calls == 2 && len(req.URL.String()) != maxURL {
					t.Fatalf("encoded URL size = %d; want %d", len(req.URL.String()), maxURL)
				}
				return chainResponse(200, `<div class="t0">Translated</div>`), nil
			})})
			if err != nil {
				t.Fatal(err)
			}
			got, err := chain.Translate(t.Context(), "fr", "en", []string{"Bonjour", tc.finalLine})
			if tc.wantCalls == 0 {
				if got != nil || err == nil || errors.Is(err, ErrLimit) {
					t.Fatalf("oversize input returned %q, %v; want no text and a non-limit error", got, err)
				}
			} else if err != nil || !slices.Equal(got, []string{"Translated", "Translated"}) {
				t.Fatalf("at-limit input returned %q, %v; want both translations", got, err)
			}
			if calls != tc.wantCalls {
				t.Fatalf("requests = %d; want %d", calls, tc.wantCalls)
			}
		})
	}
}

const (
	googleHost = "translate.google.com"
	geminiHost = "generativelanguage.googleapis.com"
)

func TestGoogleGeminiLimitStateResetsForEachChain(t *testing.T) {
	cfg := ConfigFromSettings(settings.TranslationConfig{
		GoogleWebPriority: 2,
		Gemini:            settings.GeminiTranslationConfig{Priority: 1, Model: "test-model", APIKey: "test-key"},
	})
	var requests []string
	client := &http.Client{Transport: chainTransport(func(req *http.Request) (*http.Response, error) {
		requests = append(requests, req.URL.Host)
		if req.URL.Host == geminiHost {
			if req.URL.Path != "/v1beta/models/test-model:generateContent" || req.Header.Get("x-goog-api-key") != "test-key" {
				t.Fatal("Gemini request did not use the saved model and key")
			}
			return chainResponse(http.StatusTooManyRequests, ""), nil
		}
		if req.Header.Get("x-goog-api-key") != "" {
			t.Fatal("Google web request carried a Gemini key")
		}
		return chainResponse(http.StatusOK, `<div class="t0">Hello</div>`), nil
	})}
	newRun := func() *Chain {
		t.Helper()
		chain, err := NewChain(cfg, client)
		if err != nil {
			t.Fatal(err)
		}
		return chain
	}
	translate := func(chain *Chain) {
		t.Helper()
		got, err := chain.Translate(t.Context(), "fr", "en", []string{"Bonjour"})
		if err != nil || !slices.Equal(got, []string{"Hello"}) {
			t.Fatalf("Translate = %q, %v; want Google web output", got, err)
		}
	}
	first := newRun()
	translate(first)
	translate(first)
	translate(newRun())
	if want := []string{geminiHost, googleHost, googleHost, geminiHost, googleHost}; !slices.Equal(requests, want) {
		t.Fatalf("request order = %q; want %q", requests, want)
	}
}

func TestGoogleLimitRestartsAllCuesOnGemini(t *testing.T) {
	for _, tc := range []struct {
		name         string
		geminiStatus int
	}{
		{"Gemini succeeds", http.StatusOK},
		{"Gemini is also limited", http.StatusTooManyRequests},
	} {
		t.Run(tc.name, func(t *testing.T) {
			texts := []string{"Bonjour", "Bonsoir"}
			var calls []string
			client := &http.Client{Transport: chainTransport(func(req *http.Request) (*http.Response, error) {
				calls = append(calls, req.URL.Host)
				if req.URL.Host == googleHost {
					if req.URL.Query().Get("q") == "Bonjour" {
						return chainResponse(http.StatusOK, `<div class="t0">Google's hello</div>`), nil
					}
					return chainResponse(http.StatusTooManyRequests, ""), nil
				}
				defer req.Body.Close()
				var request struct {
					Contents []struct{ Parts []struct{ Text string } }
				}
				if err := json.NewDecoder(req.Body).Decode(&request); err != nil || len(request.Contents) != 1 || len(request.Contents[0].Parts) != 1 {
					t.Fatalf("unexpected Gemini request structure: %v", err)
				}
				var received []string
				if err := json.Unmarshal([]byte(request.Contents[0].Parts[0].Text), &received); err != nil || !slices.Equal(received, texts) {
					t.Fatalf("Gemini received %q, %v; want both original cues", received, err)
				}
				return chainResponse(tc.geminiStatus, `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"[\"Good morning\",\"Good evening\"]"}]}}]}`), nil
			})}
			chain, err := NewChain(Config{GoogleWebPriority: 1, Gemini: GeminiConfig{Priority: 2, Model: "test-model", APIKey: "test-key"}}, client)
			if err != nil {
				t.Fatal(err)
			}
			got, err := chain.Translate(t.Context(), "fr", "en", texts)
			if tc.geminiStatus == http.StatusTooManyRequests {
				if got != nil || !errors.Is(err, ErrLimit) {
					t.Fatalf("limited chain returned %q, %v; want no text and ErrLimit", got, err)
				}
			} else if err != nil || !slices.Equal(got, []string{"Good morning", "Good evening"}) {
				t.Fatalf("Translate = %q, %v; want both Gemini translations", got, err)
			}
			if want := []string{googleHost, googleHost, geminiHost}; !slices.Equal(calls, want) {
				t.Fatalf("requests = %q; want %q", calls, want)
			}
		})
	}
}

func TestGeminiFailureAndCancellationDoNotFallback(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		cancel bool
	}{
		{"not found", http.StatusNotFound, false},
		{"unavailable", http.StatusServiceUnavailable, false},
		{"canceled at limit", http.StatusTooManyRequests, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const model, key, cue, body = "model-private", "key-private", "cue-private", "body-private"
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			client := &http.Client{Transport: chainTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.URL.Host != geminiHost {
					t.Fatalf("unexpected fallback to %s", req.URL.Host)
				}
				if tc.cancel {
					cancel()
				}
				return chainResponse(tc.status, strings.Join([]string{req.URL.String(), key, cue, body}, " ")), nil
			})}
			chain, err := NewChain(Config{GoogleWebPriority: 2, Gemini: GeminiConfig{Priority: 1, Model: model, APIKey: key}}, client)
			if err != nil {
				t.Fatal(err)
			}
			got, err := chain.Translate(ctx, "fr", "en", []string{cue})
			if got != nil || err == nil || errors.Is(err, ErrLimit) || errors.Is(err, context.Canceled) != tc.cancel || calls != 1 {
				t.Fatalf("Translate = %q, %v after %d calls; want the original failure and no fallback", got, err, calls)
			}
			for _, secret := range []string{model, key, cue, body, "https://"} {
				if strings.Contains(err.Error(), secret) {
					t.Fatal("error exposed upstream or request data")
				}
			}
		})
	}
}

func TestEngineResponseByteLimit(t *testing.T) {
	for _, engine := range []struct {
		name, host, body string
		cfg              Config
	}{
		{"Google web", googleHost, `<div class="t0">Hello</div>`, Config{GoogleWebPriority: 1, Gemini: GeminiConfig{Priority: 2, Model: "test-model", APIKey: "test-key"}}},
		{"Gemini", geminiHost, `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"[\"Hello\"]"}]}}]}`, Config{GoogleWebPriority: 2, Gemini: GeminiConfig{Priority: 1, Model: "test-model", APIKey: "test-key"}}},
	} {
		t.Run(engine.name, func(t *testing.T) {
			for _, tc := range []struct {
				name  string
				extra int
			}{
				{"exact limit", 0},
				{"one byte over", 1},
			} {
				t.Run(tc.name, func(t *testing.T) {
					calls := 0
					client := &http.Client{Transport: chainTransport(func(req *http.Request) (*http.Response, error) {
						calls++
						if req.URL.Host != engine.host {
							t.Fatalf("unexpected fallback to %s", req.URL.Host)
						}
						const maxResponse = 2 * 1024 * 1024
						return chainResponse(http.StatusOK, engine.body+strings.Repeat(" ", maxResponse-len(engine.body)+tc.extra)), nil
					})}
					chain, err := NewChain(engine.cfg, client)
					if err != nil {
						t.Fatal(err)
					}
					got, err := chain.Translate(t.Context(), "fr", "en", []string{"Bonjour"})
					if calls != 1 {
						t.Fatalf("requests = %d; want one", calls)
					}
					if tc.extra == 0 {
						if err != nil || !slices.Equal(got, []string{"Hello"}) {
							t.Fatalf("at-limit Translate = %q, %v; want translated text", got, err)
						}
					} else if got != nil || err == nil || errors.Is(err, ErrLimit) {
						t.Fatalf("oversize Translate = %q, %v; want non-limit rejection and no text", got, err)
					}
				})
			}
		})
	}
}

func TestTranslationRequestTimeoutDefaultsWithoutMutatingClient(t *testing.T) {
	for _, tc := range []struct {
		name       string
		configured time.Duration
		want       time.Duration
	}{
		{"default", 0, 30 * time.Second},
		{"explicit", 5 * time.Second, 5 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Timeout: tc.configured, Transport: chainTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				deadline, ok := req.Context().Deadline()
				if remaining := time.Until(deadline); !ok || remaining > tc.want || remaining < tc.want-time.Second {
					t.Fatalf("request time until deadline = %v; want about %v", remaining, tc.want)
				}
				return chainResponse(http.StatusOK, `<div class="t0">Hello</div>`), nil
			})}
			chain, err := NewChain(Config{GoogleWebPriority: 1}, client)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := chain.Translate(t.Context(), "fr", "en", []string{"Bonjour"}); err != nil || calls != 1 {
				t.Fatalf("Translate returned %v after %d calls; want success after one call", err, calls)
			}
			if client.Timeout != tc.configured || client.CheckRedirect != nil {
				t.Fatal("chain mutated caller's HTTP client")
			}
		})
	}
}
