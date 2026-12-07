// Package tvdb reads aired-order metadata from TheTVDB's v4 API.
package tvdb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrNotFound means TVDB does not know the requested series.
var ErrNotFound = errors.New("TVDB series not found")

// Series is the portion of a TVDB extended series record used by the catalog.
type Series struct {
	Seasons []Season `json:"seasons"`
	Genres  []Genre  `json:"genres"`
}

// Season describes a season and its numbering order.
type Season struct {
	Number int `json:"number"`
	Type   struct {
		Type string `json:"type"`
	} `json:"type"`
}

// Genre carries the slug from the extended series record.
type Genre struct {
	Slug string `json:"slug"`
}

// Episode is an episode in the order requested from TVDB.
type Episode struct {
	ID             int    `json:"id"`
	SeasonNumber   int    `json:"seasonNumber"`
	Number         int    `json:"number"`
	AbsoluteNumber int    `json:"absoluteNumber"`
	Name           string `json:"name"`
	Overview       string `json:"overview"`
	Aired          string `json:"aired"`
	Runtime        int    `json:"runtime"`
}

type session struct{ token string }

// Client reads metadata using a shared TVDB login. It is safe for concurrent use.
type Client struct {
	baseURL string
	login   loginRequest
	http    *http.Client
	mu      sync.Mutex
	session *session
}

type loginRequest struct {
	APIKey string `json:"apikey"`
	PIN    string `json:"pin,omitempty"`
}

// New constructs a TVDB v4 client for baseURL, including its /v4 prefix.
func New(baseURL, apiKey, pin string) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), login: loginRequest{APIKey: apiKey, PIN: pin}, http: &http.Client{Timeout: 30 * time.Second}}
}

// Series fetches the short extended series record.
func (c *Client) Series(ctx context.Context, id int) (Series, error) {
	var result struct {
		Data *Series `json:"data"`
	}
	if err := c.get(ctx, fmt.Sprintf("/series/%d/extended?short=true", id), &result); err != nil {
		return Series{}, err
	}
	if result.Data == nil {
		return Series{}, fmt.Errorf("TVDB series %d: missing data", id)
	}
	return *result.Data, nil
}

// Episodes fetches all pages of the official (aired) order in language, such as "fra".
func (c *Client) Episodes(ctx context.Context, id int, language string) ([]Episode, error) {
	var episodes []Episode
	for page := 0; ; {
		var result struct {
			Data *struct {
				Episodes []Episode `json:"episodes"`
			} `json:"data"`
			Links struct {
				Next *string `json:"next"`
			} `json:"links"`
		}
		if err := c.get(ctx, fmt.Sprintf("/series/%d/episodes/official/%s?page=%d", id, url.PathEscape(language), page), &result); err != nil {
			return nil, err
		}
		if result.Data == nil {
			return nil, fmt.Errorf("TVDB episodes for series %d, page %d: missing data", id, page)
		}
		episodes = append(episodes, result.Data.Episodes...)
		if result.Links.Next == nil {
			return episodes, nil
		}
		// Use the advertised page number, never the advertised host or path.
		next, err := url.Parse(*result.Links.Next)
		if err != nil {
			return nil, fmt.Errorf("TVDB episodes: invalid next page link: %w", err)
		}
		number, err := strconv.Atoi(next.Query().Get("page"))
		if err != nil || number <= page {
			return nil, fmt.Errorf("TVDB episodes: invalid next page after %d", page)
		}
		page = number
	}
}

func (c *Client) get(ctx context.Context, path string, result any) error {
	current, err := c.authenticate(ctx, nil)
	if err != nil {
		return err
	}
	status, err := c.request(ctx, http.MethodGet, path, current.token, nil, result)
	if status == http.StatusUnauthorized {
		current, err = c.authenticate(ctx, current)
		if err != nil {
			return err
		}
		status, err = c.request(ctx, http.MethodGet, path, current.token, nil, result)
	}
	if status == http.StatusNotFound {
		return ErrNotFound
	}
	return err
}

func (c *Client) authenticate(ctx context.Context, rejected *session) (*session, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session != nil && c.session != rejected {
		return c.session, nil
	}
	c.session = nil
	body, err := json.Marshal(c.login) //nolint:gosec // TVDB's login endpoint requires these credentials in the JSON body.
	if err != nil {
		return nil, err
	}
	var result struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if _, err := c.request(ctx, http.MethodPost, "/login", "", body, &result); err != nil {
		return nil, err
	}
	if result.Data.Token == "" {
		return nil, errors.New("TVDB login returned no token")
	}
	c.session = &session{token: result.Data.Token}
	return c.session, nil
}

func (c *Client) request(ctx context.Context, method, path, token string, body []byte, result any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, fmt.Errorf("TVDB: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("TVDB: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return res.StatusCode, fmt.Errorf("TVDB %s %s: HTTP %d", method, path, res.StatusCode)
	}
	if err := json.NewDecoder(res.Body).Decode(result); err != nil {
		return res.StatusCode, fmt.Errorf("decode TVDB %s: %w", path, err)
	}
	return res.StatusCode, nil
}
