// Package opensubtitlescom implements the direct OpenSubtitles.com exchanges.
package opensubtitlescom

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
)

const (
	apiBase       = "https://api.opensubtitles.com/api/v1/"
	userAgent     = "Armadarr"
	metadataLimit = 2 << 20
)

// Credentials identify the application and, when supplied, the user account.
type Credentials struct {
	APIKey   string
	Username string
	Password string
}

// Client makes requests via the caller's transport and timeout policy.
type Client struct {
	http    http.Client
	creds   Credentials
	session atomic.Pointer[loginSession] // cached for downloads only
}

// New validates credentials without making a request. A key without an account enables only
// app-key exchanges. No redirects or cookie-based exchanges have been qualified.
func New(client *http.Client, creds Credentials) (*Client, error) {
	if client == nil || !validHeaderToken(creds.APIKey) ||
		((creds.Username != "" || creds.Password != "") &&
			(strings.TrimSpace(creds.Username) == "" || strings.TrimSpace(creds.Password) == "")) {
		return nil, errors.New("invalid OpenSubtitles.com configuration")
	}
	direct := *client
	direct.Jar = nil
	direct.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{http: direct, creds: creds}, nil
}

func validHeaderToken(value string) bool {
	return value != "" && strings.IndexFunc(value, func(r rune) bool { return r <= ' ' || r >= 127 }) < 0
}

func newRequest(ctx context.Context, method, target string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept-Encoding", "identity")
	return req, nil
}

func (c *Client) api(ctx context.Context, path string, body any, token string, reply any) (int, error) {
	resp, err := c.requestAPI(ctx, path, body, token)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, statusError(resp)
	}
	return resp.StatusCode, decodeReply(ctx, resp, reply)
}

// requestAPI keeps application and bearer headers on the fixed API origin only.
func (c *Client) requestAPI(ctx context.Context, path string, body any, token string) (*http.Response, error) {
	method := http.MethodGet
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
		}
		method, reader = http.MethodPost, bytes.NewReader(data)
	}
	req, err := newRequest(ctx, method, apiBase+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Api-Key", c.creds.APIKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.http.Do(req) //nolint:gosec // fixed HTTPS API origin, redirects disabled
	if err != nil {
		return nil, unreachable(ctx)
	}
	return resp, nil
}

func decodeReply(ctx context.Context, resp *http.Response, reply any) error {
	data, err := readBody(resp, metadataLimit)
	switch {
	case errors.Is(err, errOversize):
		return &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	case err != nil:
		return unreachable(ctx)
	case json.Unmarshal(data, reply) != nil:
		return &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	default:
		return nil
	}
}

var errOversize = errors.New("OpenSubtitles.com response exceeds limit")

func readBody(resp *http.Response, limit int64) ([]byte, error) {
	if resp.ContentLength > limit {
		return nil, errOversize
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err == nil && int64(len(data)) > limit {
		return nil, errOversize
	}
	return data, err
}

func unreachable(ctx context.Context) error {
	return &indexerhttp.Error{Failure: indexerhttp.Unreachable, Err: ctx.Err()}
}

func statusError(resp *http.Response) *indexerhttp.Error {
	failure := indexerhttp.InvalidResponse
	switch status := resp.StatusCode; {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		failure = indexerhttp.Unauthorized
	case status == http.StatusTooManyRequests:
		failure = indexerhttp.RateLimited
	case status >= 500 && status < 600:
		failure = indexerhttp.Unreachable
	}
	return &indexerhttp.Error{Failure: failure, RetryAfter: retryAfter(resp.Header.Get("Retry-After"))}
}

func retryAfter(raw string) time.Duration {
	if seconds, err := strconv.ParseUint(raw, 10, 63); err == nil {
		return time.Duration(min(seconds, uint64(math.MaxInt64/int64(time.Second)))) * time.Second
	}
	if date, err := http.ParseTime(raw); err == nil {
		return max(0, time.Until(date))
	}
	return 0
}
