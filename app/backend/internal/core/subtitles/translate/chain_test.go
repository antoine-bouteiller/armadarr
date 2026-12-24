package translate

import (
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
)

type chainTransport func(*http.Request) (*http.Response, error)

func (f chainTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func chainResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

var (
	bothProviders = settings.TranslationConfig{
		Gemini:          settings.GeminiTranslationConfig{Enabled: true, Model: "test-model", APIKey: "test-key"},
		GoogleTranslate: settings.GoogleTranslationConfig{Enabled: true},
	}
	googleOnly = settings.TranslationConfig{GoogleTranslate: settings.GoogleTranslationConfig{Enabled: true}}
)

func configuredChain(t *testing.T, cfg settings.TranslationConfig, client *http.Client) *Chain {
	t.Helper()
	chain, err := newChain(builtins(cfg), client)
	if err != nil {
		t.Fatal(err)
	}
	return chain
}

func TestChainStartsOverAtTheNextRun(t *testing.T) {
	requests := 0
	client := &http.Client{Transport: chainTransport(func(*http.Request) (*http.Response, error) {
		requests++
		if requests == 1 {
			response := chainResponse(429, "")
			response.Header.Set("Retry-After", "3600")
			return response, nil
		}
		return chainResponse(200, `<div class="t0">Good night</div>`), nil
	})}
	first := configuredChain(t, googleOnly, client)
	for range 2 {
		got, err := first.Translate(t.Context(), "fr", "en", []string{"Bonne nuit"})
		if got != nil || !errors.Is(err, ErrLimit) {
			t.Fatalf("limited run = %q, %v; want ErrLimit", got, err)
		}
	}
	second := configuredChain(t, googleOnly, client)
	got, err := second.Translate(t.Context(), "fr", "en", []string{"Bonne nuit"})
	if !reflect.DeepEqual(got, []string{"Good night"}) || err != nil || requests != 2 {
		t.Fatalf("new run = %q, %v, %d requests; want Good night after 2 total requests", got, err, requests)
	}
}
