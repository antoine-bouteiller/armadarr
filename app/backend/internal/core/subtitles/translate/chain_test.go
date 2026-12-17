package translate

import (
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

type chainTransport func(*http.Request) (*http.Response, error)

func (f chainTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func chainResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

func TestChainStartsOverAtTheNextRun(t *testing.T) {
	cfg := Config{GoogleWebPriority: 1}
	requests := 0
	client := &http.Client{Transport: chainTransport(func(*http.Request) (*http.Response, error) {
		requests++
		if requests == 1 {
			return chainResponse(429, ""), nil
		}
		return chainResponse(200, `<div class="t0">Good night</div>`), nil
	})}
	first, err := NewChain(cfg, client)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, err := first.Translate(t.Context(), "fr", "en", []string{"Bonne nuit"})
		if got != nil || !errors.Is(err, ErrLimit) {
			t.Fatalf("limited run = %q, %v; want ErrLimit", got, err)
		}
	}
	second, err := NewChain(cfg, client)
	if err != nil {
		t.Fatal(err)
	}
	got, err := second.Translate(t.Context(), "fr", "en", []string{"Bonne nuit"})
	if !reflect.DeepEqual(got, []string{"Good night"}) || err != nil || requests != 2 {
		t.Fatalf("new run = %q, %v, %d requests; want Good night after 2 total requests", got, err, requests)
	}
}
