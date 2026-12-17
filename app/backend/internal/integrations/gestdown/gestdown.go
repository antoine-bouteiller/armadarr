// Package gestdown translates the anonymous Subvault HTTP API.
package gestdown

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/byparr"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
)

const (
	host   = "api.subvault.tv"
	origin = "https://" + host
)

// Client uses the application-supplied HTTP transport for all Subvault requests.
type Client struct {
	http *http.Client
}

// New creates a Subvault client without making a request.
func New(client *http.Client) *Client {
	copyClient := *client
	copyClient.Jar = nil // Subvault is anonymous; do not use the caller's cookie jar.
	previous := client.CheckRedirect
	copyClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if !qualifiedRedirect(req) || len(via) >= 10 {
			return http.ErrUseLastResponse
		}
		if previous != nil {
			if err := previous(req, via); err != nil {
				return err
			}
			if !qualifiedRedirect(req) {
				return http.ErrUseLastResponse
			}
		}
		return nil
	}
	return &Client{http: &copyClient}
}

func qualifiedRedirect(req *http.Request) bool {
	return req.URL.Scheme == "https" && strings.EqualFold(req.URL.Host, host) && req.URL.User == nil &&
		(req.Host == "" || strings.EqualFold(req.Host, host)) && validPath(req.URL.RequestURI())
}

type show struct {
	ID     string `json:"id"`
	TVDBID int32  `json:"tvDbId"`
}

type subtitle struct {
	ID              string `json:"subtitleId"`
	Completed       bool   `json:"completed"`
	Language        string `json:"language"`
	HearingImpaired bool   `json:"hearingImpaired"`
	Version         string `json:"version"`
	DownloadURI     string `json:"downloadUri"`
}

// Match describes one completed result, separating its identity from its download path.
type Match struct {
	ID              string
	Language        string
	HearingImpaired bool
	Version         string
	DownloadURI     string
}

// Test checks a known show lookup; success proves metadata reachability only.
func (c *Client) Test(ctx context.Context) error {
	const probeTVDBID = 81189
	ids, err := c.showIDs(ctx, probeTVDBID)
	if err == nil && len(ids) == 0 {
		return &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	return err
}

func (c *Client) showIDs(ctx context.Context, tvdbID int32) ([]string, error) {
	var listing struct {
		Shows []show `json:"shows"`
	}
	err := c.lookup(ctx, fmt.Sprintf("/shows/external/tvdb/%d", tvdbID), &listing)
	if errors.Is(err, errNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if listing.Shows == nil {
		return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	var ids []string
	for _, show := range listing.Shows {
		if show.TVDBID == tvdbID && show.ID != "" && show.ID != "." && show.ID != ".." && !strings.ContainsAny(show.ID, `/\`) {
			ids = append(ids, show.ID)
		}
	}
	return ids, nil
}

// SupportsLanguage reports whether Subvault has a qualified search path for the language.
func SupportsLanguage(language string) bool { return language == "en" }

// SearchEpisode searches TVDB-linked shows in an explicitly qualified language.
func (c *Client) SearchEpisode(ctx context.Context, tvdbID int32, season, episode int, language string) ([]Match, error) {
	if !SupportsLanguage(language) || tvdbID <= 0 {
		return nil, nil
	}
	ids, err := c.showIDs(ctx, tvdbID)
	if err != nil {
		return nil, err
	}
	var matches []Match
	for _, id := range ids {
		var results struct {
			Subtitles []subtitle `json:"matchingSubtitles"`
		}
		path := fmt.Sprintf("/subtitles/get/%s/%d/%d/English", url.PathEscape(id), season, episode)
		if err := c.lookup(ctx, path, &results); errors.Is(err, errNotFound) {
			continue
		} else if err != nil {
			return nil, err
		}
		if results.Subtitles == nil {
			return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
		}
		for _, result := range results.Subtitles {
			if !result.Completed || strings.TrimSpace(result.ID) == "" || !strings.EqualFold(strings.TrimSpace(result.Language), "English") || !validPath(result.DownloadURI) {
				continue
			}
			matches = append(matches, Match{result.ID, "en", result.HearingImpaired, result.Version, result.DownloadURI})
		}
	}
	return matches, nil
}

// ErrPayload means a successful download returned bytes outside the qualified size or encoding.
var ErrPayload = errors.New("invalid Subvault subtitle payload")

var (
	errNotFound     = errors.New("resource not found")
	errBodyTooLarge = errors.New("response body too large")
)

func validPath(path string) bool {
	parsed, err := url.Parse(path)
	return err == nil && strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "//") &&
		!strings.HasPrefix(parsed.Path, "//") && !strings.Contains(parsed.Path, `\`) && !strings.Contains(path, "#")
}

func (c *Client) lookup(ctx context.Context, path string, target any) error {
	body, err := c.get(ctx, path, indexerhttp.ListLimit)
	if errors.Is(err, errBodyTooLarge) {
		return &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	if err != nil {
		return err
	}
	if json.Unmarshal(body, target) != nil {
		return &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	return nil
}

// Download fetches the stored path and reads at most limit+1 bytes to detect oversize responses.
func (c *Client) Download(ctx context.Context, path string, limit int) ([]byte, error) {
	body, err := c.get(ctx, path, limit)
	switch {
	case errors.Is(err, errNotFound):
		return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	case errors.Is(err, errBodyTooLarge), err == nil && !utf8.Valid(body):
		return nil, ErrPayload
	default:
		return body, err
	}
}

func (c *Client) get(ctx context.Context, path string, limit int) ([]byte, error) {
	if !validPath(path) {
		return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+path, http.NoBody)
	if err != nil {
		return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	req.Header.Set("Accept-Encoding", "identity") // Bound the raw body, not net/http's implicit gzip decoding.
	resp, err := c.http.Do(req)                   //nolint:gosec // Requests and redirects use the fixed Subvault origin.
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, byparr.ErrBlocked) {
			failure := &indexerhttp.Error{Failure: indexerhttp.Blocked}
			var hint interface{ RetryAfter() string }
			if errors.As(err, &hint) {
				failure.RetryAfter = retryAfter(hint.RetryAfter())
			}
			return nil, failure
		}
		return nil, &indexerhttp.Error{Failure: indexerhttp.Unreachable}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errNotFound
	}
	if resp.StatusCode != http.StatusOK {
		failure := indexerhttp.InvalidResponse
		switch {
		case resp.StatusCode == http.StatusLocked || resp.StatusCode == http.StatusTooManyRequests:
			failure = indexerhttp.RateLimited
		case resp.StatusCode >= 500:
			failure = indexerhttp.Unreachable
		}
		return nil, &indexerhttp.Error{Failure: failure, RetryAfter: retryAfter(resp.Header.Get("Retry-After"))}
	}
	if resp.ContentLength > int64(limit) {
		return nil, errBodyTooLarge
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &indexerhttp.Error{Failure: indexerhttp.Unreachable}
	}
	if len(body) > limit {
		return nil, errBodyTooLarge
	}
	return body, nil
}

func retryAfter(raw string) time.Duration {
	raw = strings.TrimSpace(raw)
	if seconds, err := strconv.ParseUint(raw, 10, 64); err == nil {
		return time.Duration(min(seconds, uint64(math.MaxInt64/int64(time.Second)))) * time.Second
	}
	if date, err := http.ParseTime(raw); err == nil {
		return max(0, time.Until(date))
	}
	return 0
}
