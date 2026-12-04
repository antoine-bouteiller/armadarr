// Package qbittorrent is the HTTP client for qBittorrent's WebAPI v2. It returns qBittorrent's
// own types and knows nothing about Armadarr's domain.
package qbittorrent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	requestTimeout = 10 * time.Second
	maxBodyBytes   = 64 << 20
	maxDrainBytes  = 4 << 10
)

// Config holds one client's connection settings.
type Config struct {
	BaseURL  string
	Username string // "" when the client needs no login
	Password string
}

// Client is one qBittorrent session: a cookie jar, a sync cursor and a cached WebAPI version.
// Its methods are safe for concurrent use, but Sync calls must not overlap.
type Client struct {
	base     *url.URL
	referer  string
	username string
	password string
	http     *http.Client

	authSem chan struct{} // holds one token while a login runs
	stateMu sync.Mutex
	loginID uint64 // number of successful logins

	syncMu   sync.Mutex
	rid      int
	torrents map[string]Torrent

	versionMu sync.Mutex
	version   *apiVersion
}

// New validates cfg and returns a client. It does no I/O.
func New(cfg Config) (*Client, error) {
	base, err := url.Parse(cfg.BaseURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Hostname() == "" ||
		base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" {
		return nil, errors.New("qbittorrent base URL must be an http or https URL without credentials, query or fragment")
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, fmt.Errorf("create cookie jar: %w", err)
	}

	return &Client{
		authSem:  make(chan struct{}, 1),
		base:     base,
		referer:  base.String(),
		username: cfg.Username,
		password: cfg.Password,
		http: &http.Client{
			Jar:     jar,
			Timeout: requestTimeout,
			// A redirect could resend credentials or cookies to another host, or turn a POST
			// into a GET. The 3xx answer is surfaced as an invalid response instead.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// request describes one call so that it can be built again for a retry.
type request struct {
	method      string
	path        string
	query       url.Values
	body        []byte
	contentType string
}

func (c *Client) build(ctx context.Context, spec request) (*http.Request, error) {
	endpoint := c.base.JoinPath("api/v2", spec.path)
	if len(spec.query) > 0 {
		endpoint.RawQuery = spec.query.Encode()
	}

	var body io.Reader
	if spec.body != nil {
		body = bytes.NewReader(spec.body)
	}

	req, err := http.NewRequestWithContext(ctx, spec.method, endpoint.String(), body)
	if err != nil {
		return nil, &Error{Reason: Unreachable, Err: errors.New("build request")}
	}

	if spec.contentType != "" {
		req.Header.Set("Content-Type", spec.contentType)
	}

	return req, nil
}

// send performs one HTTP exchange. The error never carries the URL.
func (c *Client) send(ctx context.Context, spec request) (*http.Response, error) {
	req, err := c.build(ctx, spec)
	if err != nil {
		return nil, err
	}

	if spec.path == "auth/login" {
		req.Header.Set("Referer", c.referer)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, &Error{Reason: Unreachable, Err: sanitizeTransport(err)}
	}

	return resp, nil
}

func closeBody(resp *http.Response) {
	_, _ = io.CopyN(io.Discard, resp.Body, maxDrainBytes)
	_ = resp.Body.Close()
}

func unexpectedStatus(resp *http.Response) *Error {
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return &Error{Reason: InvalidResponse, Err: errors.New("unexpected redirect")}
	}

	return &Error{Reason: InvalidResponse, Err: fmt.Errorf("unexpected status %d", resp.StatusCode)}
}

// do sends spec and returns the response, whatever its status except 403. A 403 triggers one new
// login, shared with concurrent callers, and one retry; a second 403 is Unauthorized. The caller
// closes the body of a returned response.
func (c *Client) do(ctx context.Context, spec request) (*http.Response, error) {
	seen := c.currentLogin()

	if c.username != "" && seen == 0 {
		var err error
		if seen, err = c.authenticate(ctx, seen); err != nil {
			return nil, err
		}
	}

	resp, err := c.send(ctx, spec)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusForbidden {
		return resp, nil
	}

	closeBody(resp)

	if c.username == "" {
		return nil, &Error{Reason: Unauthorized, Err: errors.New("access forbidden")}
	}

	if _, err := c.authenticate(ctx, seen); err != nil {
		return nil, err
	}

	resp, err = c.send(ctx, spec)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode == http.StatusForbidden {
		closeBody(resp)

		return nil, &Error{Reason: Unauthorized, Err: errors.New("session refused after login")}
	}

	return resp, nil
}

func (c *Client) currentLogin() uint64 {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()

	return c.loginID
}

// authenticate logs in unless another caller already did since seen, and returns the current
// login number.
func (c *Client) authenticate(ctx context.Context, seen uint64) (uint64, error) {
	select {
	case c.authSem <- struct{}{}:
		defer func() { <-c.authSem }()
	case <-ctx.Done():
		return 0, &Error{Reason: Unreachable, Err: ctx.Err()}
	}

	if now := c.currentLogin(); now != seen {
		return now, nil
	}

	form := url.Values{"username": {c.username}, "password": {c.password}}

	resp, err := c.send(ctx, request{
		method:      http.MethodPost,
		path:        "auth/login",
		body:        []byte(form.Encode()),
		contentType: "application/x-www-form-urlencoded",
	})
	if err != nil {
		return 0, err
	}
	defer closeBody(resp)

	switch {
	case resp.StatusCode == http.StatusForbidden:
		return 0, &Error{Reason: Unauthorized, Err: errors.New("login refused")}
	case resp.StatusCode != http.StatusOK:
		return 0, unexpectedStatus(resp)
	case len(resp.Cookies()) == 0:
		return 0, &Error{Reason: Unauthorized, Err: errors.New("invalid username or password")}
	}

	c.stateMu.Lock()
	defer c.stateMu.Unlock()

	c.loginID++

	return c.loginID, nil
}

// text calls r and returns a 2xx body as text, at most maxBodyBytes.
func (c *Client) text(ctx context.Context, r request) (string, error) {
	resp, err := c.do(ctx, r)
	if err != nil {
		return "", err
	}
	defer closeBody(resp)

	if resp.StatusCode/100 != 2 {
		return "", unexpectedStatus(resp)
	}

	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return "", &Error{Reason: Unreachable, Err: unwrapURL(err)}
	}

	return strings.TrimSpace(string(b)), nil
}

func unwrapURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}

	return err
}

// sanitizeTransport reduces a transport error to a cause that cannot echo response content.
// net/http formats a malformed redirect Location into its error text, so only context
// causes and network errors are kept; anything else becomes a generic error.
func sanitizeTransport(err error) error {
	err = unwrapURL(err)

	var netErr net.Error

	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.As(err, &netErr), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return err
	default:
		return errors.New("request failed")
	}
}
