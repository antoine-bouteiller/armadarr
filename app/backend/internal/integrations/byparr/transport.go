// Package byparr solves Cloudflare challenges on source requests through a Byparr instance.
package byparr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"
)

// ErrBlocked reports a challenge that the transport could not solve.
var ErrBlocked = errors.New("blocked by a challenge")

const (
	challengePeek = 64 << 10
	solutionLimit = 16 << 20
)

// framing describes how the site encoded its body, not the decoded page Byparr returns.
var framing = map[string]bool{"Content-Encoding": true, "Content-Length": true, "Transfer-Encoding": true}

type transport struct {
	base       http.RoundTripper
	endpoint   string
	maxTimeout time.Duration

	mu       sync.Mutex
	sessions map[string]*session
}

// session holds what Byparr's browser used to pass a host's challenge.
type session struct {
	jar       *cookiejar.Jar
	userAgent string
}

// NewTransport tries requests directly and sends challenged GET requests to the Byparr instance
// at baseURL. An empty baseURL disables the solver.
func NewTransport(base http.RoundTripper, baseURL string, maxTimeout time.Duration) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	t := &transport{base: base, maxTimeout: maxTimeout, sessions: map[string]*session{}}
	if baseURL != "" {
		t.endpoint = strings.TrimRight(baseURL, "/") + "/v1"
	}
	return t
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(t.withSession(req))
	if err != nil {
		return nil, err
	}
	if !challenged(resp) {
		return resp, nil
	}
	_ = resp.Body.Close()
	if req.Method != http.MethodGet || t.endpoint == "" {
		return nil, ErrBlocked
	}
	return t.solve(req)
}

func (t *transport) withSession(req *http.Request) *http.Request {
	t.mu.Lock()
	known := t.sessions[hostKey(req.URL)]
	t.mu.Unlock()
	if known == nil {
		return req
	}
	out := req.Clone(req.Context())
	for _, cookie := range known.jar.Cookies(req.URL) {
		out.AddCookie(cookie)
	}
	if known.userAgent != "" {
		out.Header.Set("User-Agent", known.userAgent)
	}
	return out
}

func challenged(resp *http.Response) bool {
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusServiceUnavailable {
		return false
	}
	if strings.EqualFold(resp.Header.Get("Cf-Mitigated"), "challenge") {
		return true
	}
	if !strings.EqualFold(resp.Header.Get("Server"), "cloudflare") {
		return false
	}
	peek, _ := io.ReadAll(io.LimitReader(resp.Body, challengePeek))
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(peek), resp.Body), resp.Body}
	return bytes.Contains(peek, []byte("<title>Just a moment...</title>"))
}

type command struct {
	Cmd               string `json:"cmd"`
	URL               string `json:"url"`
	MaxTimeout        int64  `json:"maxTimeout"`
	ReturnOnlyCookies bool   `json:"returnOnlyCookies"`
}

type answer struct {
	Status   string    `json:"status"`
	Solution *solution `json:"solution"`
}

type solution struct {
	Status      int            `json:"status"`
	Headers     map[string]any `json:"headers"`
	Response    string         `json:"response"`
	ContentType string         `json:"contentType"`
	Cookies     []cookie       `json:"cookies"`
	UserAgent   string         `json:"userAgent"`
}

type cookie struct {
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	Domain   string  `json:"domain"`
	Path     string  `json:"path"`
	Expires  float64 `json:"expires"`
	HTTPOnly bool    `json:"httpOnly"`
	Secure   bool    `json:"secure"`
}

func (t *transport) solve(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	payload, err := json.Marshal(command{Cmd: "request.get", URL: req.URL.String(), MaxTimeout: t.maxTimeout.Milliseconds()})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBlocked, err)
	}
	call, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBlocked, err)
	}
	call.Header.Set("Content-Type", "application/json")
	resp, err := t.base.RoundTrip(call)
	if err != nil {
		return nil, unsolved(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%w: solver answered %d", ErrBlocked, resp.StatusCode)
	}
	var result answer
	if err := json.NewDecoder(io.LimitReader(resp.Body, solutionLimit)).Decode(&result); err != nil {
		return nil, unsolved(ctx, err)
	}
	found := result.Solution
	if result.Status != "ok" || found == nil || found.Response == "" || found.Status < 100 || found.Status > 599 {
		return nil, fmt.Errorf("%w: solver found no page", ErrBlocked)
	}
	t.remember(req.URL, found)
	return found.response(req), nil
}

func unsolved(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("%w: %w", ErrBlocked, err)
}

func (t *transport) remember(source *url.URL, found *solution) {
	jar, _ := cookiejar.New(nil) // Never fails without options.
	cookies := make([]*http.Cookie, 0, len(found.Cookies))
	for _, c := range found.Cookies {
		parsed := &http.Cookie{Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path, Secure: c.Secure, HttpOnly: c.HTTPOnly} //nolint:gosec // Replays the attributes the site set.
		if c.Expires > 0 {
			parsed.Expires = time.Unix(int64(c.Expires), 0)
		}
		cookies = append(cookies, parsed)
	}
	jar.SetCookies(source, cookies)
	t.mu.Lock()
	t.sessions[hostKey(source)] = &session{jar: jar, userAgent: found.UserAgent}
	t.mu.Unlock()
}

func (s *solution) response(req *http.Request) *http.Response {
	header := http.Header{}
	for key, value := range s.Headers {
		if text, ok := value.(string); ok && !framing[http.CanonicalHeaderKey(key)] {
			header.Add(key, text)
		}
	}
	if s.ContentType != "" {
		header.Set("Content-Type", s.ContentType)
	}
	return &http.Response{
		Status:        fmt.Sprintf("%d %s", s.Status, http.StatusText(s.Status)),
		StatusCode:    s.Status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        header,
		Body:          io.NopCloser(strings.NewReader(s.Response)),
		ContentLength: int64(len(s.Response)),
		Request:       req,
	}
}

func hostKey(u *url.URL) string { return strings.ToLower(u.Host) }
