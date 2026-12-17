package translate

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestGoogleWebReturnsOrderedCueLines(t *testing.T) {
	var queries []string
	chain, err := NewChain(Config{GoogleWebPriority: 1}, &http.Client{Transport: chainTransport(func(req *http.Request) (*http.Response, error) {
		params := req.URL.Query()
		if req.Method != http.MethodGet || req.URL.Scheme != "https" || req.URL.Host != "translate.google.com" || req.URL.Path != "/m" || params.Get("sl") != "fr" || params.Get("tl") != "en" {
			t.Fatalf("unexpected Google web request: %s %s", req.Method, req.URL)
		}
		queries = append(queries, params.Get("q"))
		body := map[string]string{
			"Café & thé ?":          `<div class="extra t0"><span>Coffee</span> &amp; tea?</div>`,
			"Deux s'il vous plaît.": `<div class="result-container">Two, please.</div>`,
			"Merci !":               `<div class="result-container">Thank you!</div>`,
		}[params.Get("q")]
		return chainResponse(200, body), nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	got, err := chain.Translate(t.Context(), "fr", "en", []string{"Café & thé ?\nDeux s'il vous plaît.", "Merci !"})
	if err != nil || !slices.Equal(got, []string{"Coffee & tea?\nTwo, please.", "Thank you!"}) {
		t.Fatalf("Translate = %q, %v", got, err)
	}
	if !slices.Equal(queries, []string{"Café & thé ?", "Deux s'il vous plaît.", "Merci !"}) {
		t.Fatalf("Google query sequence = %q", queries)
	}
}

func TestGoogleWebRejectsMalformedLineBeforeLaterLimit(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"blank line", `<div class="t0"> </div>`},
		{"extra line break", `<div class="t0">Hello&#10;world</div>`},
		{"trailing blank line", `<div class="t0">Hello&#10; </div>`},
		{"carriage return", `<div class="t0">Hello&#13;world</div>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests []string
			client := &http.Client{Transport: chainTransport(func(req *http.Request) (*http.Response, error) {
				requests = append(requests, req.URL.Host)
				if len(requests) == 1 {
					return chainResponse(http.StatusOK, tc.body), nil
				}
				return chainResponse(http.StatusTooManyRequests, ""), nil
			})}
			chain, err := NewChain(Config{GoogleWebPriority: 1, Gemini: GeminiConfig{Priority: 2, Model: "test-model", APIKey: "test-key"}}, client)
			if err != nil {
				t.Fatal(err)
			}
			got, err := chain.Translate(t.Context(), "fr", "en", []string{"Bonjour\nAu revoir"})
			if got != nil || err == nil || errors.Is(err, ErrLimit) || !slices.Equal(requests, []string{googleHost}) {
				t.Fatalf("Translate = %q, %v after requests to %v; want a non-limit error, no text, and only the first Google request", got, err, requests)
			}
		})
	}
}

func TestGoogleWebRecognizesTrafficChallengesWithoutFollowingRedirects(t *testing.T) {
	for _, tc := range []struct {
		name, location, body string
		status               int
		limited              bool
	}{
		{name: "traffic redirect", status: 302, location: "https://www.google.com/sorry/index?continue=private-cue", limited: true},
		{name: "traffic page", status: 200, body: `<form id="captcha-form"></form>`, limited: true},
		{name: "unrelated redirect", status: 302, location: "https://unrelated.invalid/sorry/index?continue=private-cue"},
		{name: "consent redirect", status: 302, location: "https://consent.google.com/m"},
		{name: "unexpected page", status: 200, body: `<div>private-cue</div>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			chain, err := NewChain(Config{GoogleWebPriority: 1}, &http.Client{Transport: chainTransport(func(*http.Request) (*http.Response, error) {
				calls++
				response := chainResponse(tc.status, tc.body)
				response.Header.Set("Location", tc.location)
				return response, nil
			})})
			if err != nil {
				t.Fatal(err)
			}
			got, err := chain.Translate(t.Context(), "fr", "en", []string{"private-cue"})
			if got != nil || err == nil || errors.Is(err, ErrLimit) != tc.limited || strings.Contains(err.Error(), "private-cue") || calls != 1 {
				t.Fatalf("Translate = %q, %v after %d calls", got, err, calls)
			}
		})
	}
}
