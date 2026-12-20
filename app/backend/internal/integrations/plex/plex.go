// Package plex implements the HTTP protocol used by plex.tv and Plex Media Server.
package plex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const product = "Armadarr"

// Client talks to a single Plex host. It is safe for concurrent use.
type Client struct {
	baseURL string
	http    http.Client
}

// New binds a client to a Plex host and disables redirects without changing the supplied HTTP client.
// A nil HTTP client uses http.DefaultClient.
func New(baseURL string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	direct := *httpClient
	direct.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme != "https" && parsed.Scheme != "http" || parsed.Hostname() == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return &Client{http: direct}
	}
	return &Client{baseURL: strings.TrimRight(parsed.String(), "/"), http: direct}
}

// HTTPError reports a non-success status without exposing the request URL or response body.
type HTTPError struct {
	StatusCode int
	operation  string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("plex: %s: HTTP %d", e.operation, e.StatusCode)
}

func (c *Client) request(ctx context.Context, operation, method, path, clientID, token string, query url.Values) (*http.Response, error) {
	if c.baseURL == "" {
		return nil, fmt.Errorf("plex: %s: invalid base URL", operation)
	}
	target := c.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, nil)
	if err != nil {
		return nil, fmt.Errorf("plex: %s: invalid request", operation)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Plex-Product", product)
	req.Header.Set("X-Plex-Client-Identifier", clientID)
	if token != "" {
		req.Header.Set("X-Plex-Token", token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, safeError(operation, "request failed", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_ = resp.Body.Close()
		return nil, &HTTPError{StatusCode: resp.StatusCode, operation: operation}
	}
	return resp, nil
}

func safeError(operation, message string, err error) error {
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, cause) {
			return fmt.Errorf("plex: %s: %w", operation, cause)
		}
	}
	// The URL, transport error, or malformed payload can contain the token or PIN.
	return fmt.Errorf("plex: %s: %s", operation, message)
}

func readJSON[T any](ctx context.Context, c *Client, operation, method, path, clientID, token string, query url.Values) (T, error) {
	var out T
	resp, err := c.request(ctx, operation, method, path, clientID, token, query)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		var zero T
		return zero, safeError(operation, "invalid JSON response", err)
	}
	return out, nil
}

// AuthURL builds the browser URL for approving a Plex sign-in PIN.
func AuthURL(clientID, code string) string {
	query := url.Values{
		"clientID":                 {clientID},
		"code":                     {code},
		"context[device][product]": {product},
	}
	return "https://app.plex.tv/auth#?" + query.Encode()
}

// PIN is a Plex sign-in challenge. AuthToken is empty until approval.
type PIN struct {
	ID        int64     `json:"id"`
	Code      string    `json:"code"`
	AuthToken string    `json:"authToken"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// CreatePIN starts a strong PIN challenge on plex.tv.
func (c *Client) CreatePIN(ctx context.Context, clientID string) (PIN, error) {
	return readJSON[PIN](ctx, c, "create PIN", http.MethodPost, "/api/v2/pins", clientID, "", url.Values{"strong": {"true"}})
}

// CheckPIN reads a PIN's current state on plex.tv.
func (c *Client) CheckPIN(ctx context.Context, clientID string, pinID int64) (PIN, error) {
	return readJSON[PIN](ctx, c, "check PIN", http.MethodGet, "/api/v2/pins/"+strconv.FormatInt(pinID, 10), clientID, "", nil)
}

// SwitchUser returns the Home user's plex.tv token. A blank PIN is not sent.
func (c *Client) SwitchUser(ctx context.Context, clientID, accountToken, userUUID, pin string) (string, error) {
	const operation = "switch user"
	query := url.Values{}
	if pin != "" {
		query.Set("pin", pin)
	}
	type switchedUser struct {
		AuthToken string `json:"authToken"`
	}
	out, err := readJSON[switchedUser](ctx, c, operation, http.MethodPost, "/api/v2/home/users/"+url.PathEscape(userUUID)+"/switch", clientID, accountToken, query)
	if err != nil {
		return "", err
	}
	if out.AuthToken == "" {
		return "", fmt.Errorf("plex: %s: missing auth token", operation)
	}
	return out.AuthToken, nil
}

// Resource is a device reported by the plex.tv resources endpoint.
type Resource struct {
	Name             string       `json:"name"`
	ClientIdentifier string       `json:"clientIdentifier"`
	Provides         string       `json:"provides"`
	AccessToken      string       `json:"accessToken"`
	Owned            bool         `json:"owned"`
	Connections      []Connection `json:"connections"`
}

// Connection is an advertised address for a resource.
type Connection struct {
	URI   string `json:"uri"`
	Local bool   `json:"local"`
	Relay bool   `json:"relay"`
}

// HomeUser identifies a Plex Home member. Admin is true for the owner.
type HomeUser struct {
	UUID      string `json:"uuid"`
	Title     string `json:"title"`
	Admin     bool   `json:"admin"`
	Protected bool   `json:"protected"`
}

// Identity identifies the Plex Media Server that answered a connection probe.
type Identity struct {
	MachineIdentifier string `json:"machineIdentifier"`
}

// ListResources returns devices for an account or a switched Home user, without filtering discoveries.
func (c *Client) ListResources(ctx context.Context, clientID, token string) ([]Resource, error) {
	return readJSON[[]Resource](ctx, c, "list resources", http.MethodGet, "/api/v2/resources", clientID, token, url.Values{"includeHttps": {"1"}})
}

// ListHomeUsers returns the account's Plex Home members in the order plex.tv reports them.
func (c *Client) ListHomeUsers(ctx context.Context, clientID, accountToken string) ([]HomeUser, error) {
	return readJSON[homeUsers](ctx, c, "list home users", http.MethodGet, "/api/v2/home/users", clientID, accountToken, nil)
}

type homeUsers []HomeUser

func (users *homeUsers) UnmarshalJSON(data []byte) error {
	if data[0] == '[' {
		return json.Unmarshal(data, (*[]HomeUser)(users))
	}
	var list struct {
		Users []HomeUser `json:"users"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return err
	}
	*users = list.Users
	return nil
}

// Identity probes the server without a token.
func (c *Client) Identity(ctx context.Context, clientID string) (Identity, error) {
	return readContainer[Identity](ctx, c, "read identity", "/identity", clientID, "", nil)
}

func readContainer[T any](ctx context.Context, c *Client, operation, path, clientID, token string, query url.Values) (T, error) {
	type envelope struct {
		Container *T `json:"MediaContainer"`
	}
	out, err := readJSON[envelope](ctx, c, operation, http.MethodGet, path, clientID, token, query)
	if err != nil {
		var zero T
		return zero, err
	}
	if out.Container == nil {
		var zero T
		return zero, fmt.Errorf("plex: %s: missing media container", operation)
	}
	return *out.Container, nil
}
