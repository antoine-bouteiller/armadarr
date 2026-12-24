package translate

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestGoogleWebReturnsOrderedCueLines(t *testing.T) {
	var queries []string
	chain := configuredChain(t, googleOnly, &http.Client{Transport: chainTransport(func(req *http.Request) (*http.Response, error) {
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
			chain := configuredChain(t, googleOnly, client)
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
			chain := configuredChain(t, googleOnly, &http.Client{Transport: chainTransport(func(*http.Request) (*http.Response, error) {
				calls++
				response := chainResponse(tc.status, tc.body)
				response.Header.Set("Location", tc.location)
				response.Header.Set("Retry-After", "3600")
				return response, nil
			})})
			got, err := chain.Translate(t.Context(), "fr", "en", []string{"private-cue"})
			if got != nil || err == nil || errors.Is(err, ErrLimit) != tc.limited || strings.Contains(err.Error(), "private-cue") || calls != 1 {
				t.Fatalf("Translate = %q, %v after %d calls", got, err, calls)
			}
		})
	}
}

func TestGoogleWebRetriesTemporaryFailuresWithABrowserAgent(t *testing.T) {
	challenge := func() *http.Response {
		response := chainResponse(http.StatusFound, "")
		response.Header.Set("Location", "https://www.google.com/sorry/index")
		return response
	}
	for _, tc := range []struct {
		name  string
		fail  func() *http.Response
		fails int
		limit bool
		waits []time.Duration
	}{
		{"challenge clears", challenge, 2, false, []time.Duration{time.Second, 2 * time.Second}},
		{"server error clears", func() *http.Response { return chainResponse(http.StatusBadGateway, "") }, 1, false, []time.Duration{time.Second}},
		{"challenge persists", challenge, 6, true, []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var sent []time.Time
				var queries []string
				client := &http.Client{Transport: chainTransport(func(req *http.Request) (*http.Response, error) {
					if !strings.HasPrefix(req.Header.Get("User-Agent"), "Mozilla/5.0 ") {
						t.Fatalf("User-Agent = %q; want a browser's", req.Header.Get("User-Agent"))
					}
					query := req.URL.Query().Get("q")
					queries = append(queries, query)
					if query == "Bonjour" {
						return chainResponse(http.StatusOK, `<div class="t0">Hello</div>`), nil
					}
					sent = append(sent, time.Now())
					if len(sent) <= tc.fails {
						return tc.fail(), nil
					}
					return chainResponse(http.StatusOK, `<div class="t0">Goodbye</div>`), nil
				})}
				got, err := configuredChain(t, googleOnly, client).Translate(t.Context(), "fr", "en", []string{"Bonjour", "Au revoir"})
				if tc.limit && (got != nil || !errors.Is(err, ErrLimit)) || !tc.limit && (err != nil || !slices.Equal(got, []string{"Hello", "Goodbye"})) {
					t.Fatalf("Translate = %q, %v; want limit %v", got, err, tc.limit)
				}
				var waits []time.Duration
				for i := 1; i < len(sent); i++ {
					waits = append(waits, sent[i].Sub(sent[i-1]))
				}
				if !slices.Equal(waits, tc.waits) || queries[0] != "Bonjour" || slices.Contains(queries[1:], "Bonjour") {
					t.Fatalf("waited %v for %q; want %v without repeating the translated line", waits, queries, tc.waits)
				}
			})
		})
	}
}
