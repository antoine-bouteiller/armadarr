package opensubtitlescom_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/opensubtitlescom"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestSearchClassifiesFailuresWithoutUpstreamDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, body, retry string
		status            int
		failure           indexerhttp.Failure
		delay             time.Duration
	}{
		{name: "malformed JSON", status: 200, body: `{"data":[dummy-diagnostic`, failure: indexerhttp.InvalidResponse},
		{name: "malformed envelope", status: 200, body: `{"dummy-diagnostic":[]}`, failure: indexerhttp.InvalidResponse},
		{name: "rate-limited", status: 429, retry: "120", failure: indexerhttp.RateLimited, delay: 2 * time.Minute},
		{name: "upstream unavailable", status: 503, failure: indexerhttp.Unreachable},
		{name: "transport failure", failure: indexerhttp.Unreachable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests int
			body := tc.body
			if body == "" {
				body = `{"message":"dummy-diagnostic"}`
			}
			client := &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
				requests++
				if tc.status == 0 {
					return nil, errors.New("dummy-diagnostic")
				}
				resp := &http.Response{Request: req, StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
				resp.Header.Set("Retry-After", tc.retry)
				return resp, nil
			})}
			api, err := opensubtitlescom.New(client, opensubtitlescom.Credentials{APIKey: "dummy-key"})
			if err != nil {
				t.Fatal(err)
			}
			matches, err := api.Search(t.Context(), opensubtitlescom.Query{IMDbID: "tt0133093", Language: "en"})
			var provider *indexerhttp.Error
			if len(matches) != 0 || requests != 1 || !errors.As(err, &provider) || provider.Failure != tc.failure || provider.RetryAfter != tc.delay {
				t.Fatalf("search returned %v, %v in %d requests; want %s and delay %v", matches, err, requests, tc.failure, tc.delay)
			}
			if strings.Contains(err.Error(), "dummy-") || errors.Unwrap(err) != nil {
				t.Fatal("search error exposed upstream diagnostics")
			}
		})
	}
}
