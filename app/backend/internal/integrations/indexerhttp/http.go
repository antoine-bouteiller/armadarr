// Package indexerhttp handles bounded direct requests to release sources.
package indexerhttp

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/byparr"
)

// Response size limits for a listing and a torrent file.
const (
	ListLimit = 2 << 20
	FileLimit = 8 << 20
)

// Do reads a direct response and classifies failures without returning site URLs.
func Do(client *http.Client, req *http.Request, limit int64) ([]byte, error) {
	resp, err := client.Do(req) //nolint:gosec // configured feeds may be on the operator’hash local network
	if errors.Is(err, byparr.ErrBlocked) {
		var hinted interface{ RetryAfter() string }
		blocked := &Error{Failure: Blocked}
		if errors.As(err, &hinted) {
			blocked.RetryAfter = retryAfter(hinted.RetryAfter())
		}
		return nil, blocked
	}
	if err != nil {
		return nil, unreachable(req.Context())
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		failure := InvalidResponse
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			failure = Unauthorized
		case http.StatusTooManyRequests:
			failure = RateLimited
		default:
			if resp.StatusCode >= 500 {
				failure = Unreachable
			}
		}
		if resp.StatusCode == 403 || resp.StatusCode == 503 {
			if strings.EqualFold(resp.Header.Get("cf-mitigated"), "challenge") {
				failure = Blocked
			} else if strings.EqualFold(resp.Header.Get("Server"), "cloudflare") {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, min(limit, 64<<10)))
				if bytes.Contains(body, []byte("<title>Just a moment...</title>")) {
					failure = Blocked
				}
			}
		}
		return nil, &Error{Failure: failure, RetryAfter: retryAfter(resp.Header.Get("Retry-After"))}
	}
	if resp.ContentLength > limit {
		return nil, &Error{Failure: InvalidResponse}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, unreachable(req.Context())
	}
	if int64(len(body)) > limit {
		return nil, &Error{Failure: InvalidResponse}
	}
	return body, nil
}

func unreachable(ctx context.Context) error {
	return &Error{Failure: Unreachable, Err: ctx.Err()}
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

// URL validates a credential-free feed or mirror address before it is stored.
func URL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	invalid := errors.New("invalid indexer URL")
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" {
		return nil, invalid
	}
	params, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return nil, invalid
	}
	for key := range params {
		if strings.EqualFold(key, "apikey") || strings.EqualFold(key, "passkey") {
			return nil, invalid
		}
	}
	return parsed, nil
}

// Hash returns a canonical v1 info-hash, or an empty string if unknown.
func Hash(raw string) string {
	hash := strings.TrimSpace(raw)
	if len(hash) != 40 {
		return ""
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return ""
	}
	return strings.ToLower(hash)
}
