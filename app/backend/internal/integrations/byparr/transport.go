// Package byparr solves Cloudflare challenges on source requests through a Byparr instance.
package byparr

import (
	"bytes"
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

// blocked keeps the challenged response's Retry-After so the caller can back off.
type blocked struct {
	retryAfter string
	cause      error
}

func (e *blocked) Error() string {
	if e.cause == nil {
		return ErrBlocked.Error()
	}
	return ErrBlocked.Error() + ": " + e.cause.Error()
}

func (e *blocked) Is(target error) bool { return target == ErrBlocked }
func (e *blocked) Unwrap() error        { return e.cause }

// RetryAfter returns the challenged response's raw Retry-After header.
func (e *blocked) RetryAfter() string { return e.retryAfter }

const (
	challengePeek = 64 << 10
	solutionLimit = 16 << 20
)

// browserAgent replaces Go's default User-Agent, which some sites refuse with a plain 403 that is
// not a challenge.
const browserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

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
	fail := func(cause error) error {
		if err := req.Context().Err(); err != nil {
			return err
		}
		return &blocked{retryAfter: resp.Header.Get("Retry-After"), cause: cause}
	}
	if req.Method != http.MethodGet || t.endpoint == "" {
		return nil, fail(nil)
	}
	return t.solve(req, fail)
}

func (t *transport) withSession(req *http.Request) *http.Request {
	t.mu.Lock()
	known := t.sessions[hostKey(req.URL)]
	t.mu.Unlock()
	out := req.Clone(req.Context())
	if out.Header.Get("User-Agent") == "" {
		out.Header.Set("User-Agent", browserAgent)
	}
	if known == nil {
		return out
	}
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
	title := []byte("<title>Just a moment...</title>")
	var peek []byte
	chunk := make([]byte, 4<<10)
	for len(peek) < challengePeek {
		n, err := resp.Body.Read(chunk[:min(len(chunk), challengePeek-len(peek))])
		peek = append(peek, chunk[:n]...)
		if bytes.Contains(peek, title) {
			return true
		}
		if err != nil {
			break
		}
	}
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(peek), resp.Body), resp.Body}
	return false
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
	URL         string         `json:"url"`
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

func (t *transport) solve(req *http.Request, fail func(error) error) (*http.Response, error) {
	payload, err := json.Marshal(command{Cmd: "request.get", URL: req.URL.String(), MaxTimeout: t.maxTimeout.Milliseconds()})
	if err != nil {
		return nil, fail(err)
	}
	call, err := http.NewRequestWithContext(req.Context(), http.MethodPost, t.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fail(err)
	}
	call.Header.Set("Content-Type", "application/json")
	resp, err := t.base.RoundTrip(call)
	if err != nil {
		return nil, fail(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fail(fmt.Errorf("solver answered %d", resp.StatusCode))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, solutionLimit+1))
	if err != nil {
		return nil, fail(err)
	}
	var result answer
	if len(raw) > solutionLimit {
		return nil, fail(errors.New("solver answer too large"))
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fail(err)
	}
	found := result.Solution
	if result.Status != "ok" || found == nil || found.Response == "" || found.Status < 100 || found.Status > 599 {
		return nil, fail(errors.New("solver found no page"))
	}
	// The browser may have followed a redirect that the source's own client would refuse.
	final, err := url.Parse(found.URL)
	if err != nil || !strings.EqualFold(final.Scheme, req.URL.Scheme) || !strings.EqualFold(final.Host, req.URL.Host) {
		return nil, fail(errors.New("solver ended on another origin"))
	}
	t.remember(req.URL, found)
	return found.response(req), nil
}

func (t *transport) remember(source *url.URL, found *solution) {
	jar, _ := cookiejar.New(nil) // Never fails without options.
	cookies := make([]*http.Cookie, 0, len(found.Cookies))
	for _, c := range found.Cookies {
		parsed := &http.Cookie{Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path, Secure: c.Secure, HttpOnly: c.HTTPOnly} //nolint:gosec // Replays the attributes the site set.
		// Playwright marks a session cookie with -1.
		if c.Expires >= 0 {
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
