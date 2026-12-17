package opensubtitlescom

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
)

// ErrPayload identifies an oversized subtitle or one outside the qualified encoding.
var ErrPayload = errors.New("invalid OpenSubtitles.com subtitle payload")

// QuotaError reports a refused download with explicit account exhaustion evidence.
// Reset is zero if the provider did not give a qualified absolute reset.
type QuotaError struct {
	Reset time.Time
}

func (*QuotaError) Error() string { return "OpenSubtitles.com download quota exceeded" }

// The provider's published MCP fixtures use this full message for HTTP 406 exhaustion.
// An invalid file ID can also return 406; do not generalize from the status or a substring.
var quotaMessage = regexp.MustCompile(`^You have downloaded your allowed [0-9]+ subtitles for 24h\.$`)

type downloadReply struct {
	Link      string          `json:"link"`
	Remaining json.RawMessage `json:"remaining"`
	ResetUTC  json.RawMessage `json:"reset_time_utc"`
}

// Check the RFC3339 shape and zone ranges before parsing: time.Parse accepts some
// invalid spellings, such as an offset of +00:60.
var resetTimestamp = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]+)?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

func parseReset(raw json.RawMessage) time.Time {
	var stamp string
	if json.Unmarshal(raw, &stamp) != nil || !resetTimestamp.MatchString(stamp) {
		return time.Time{}
	}
	reset, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return time.Time{}
	}
	return reset.UTC()
}

func (c *Client) postDownload(ctx context.Context, fileID int64, token string, reply *downloadReply) (int, error) {
	request := struct {
		FileID int64  `json:"file_id"`
		Format string `json:"sub_format"`
	}{fileID, "srt"}
	resp, err := c.requestAPI(ctx, "download", request, token)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return resp.StatusCode, decodeReply(ctx, resp, reply)
	case http.StatusNotAcceptable:
		var refusal struct {
			Message  string          `json:"message"`
			ResetUTC json.RawMessage `json:"reset_time_utc"`
		}
		if token != "" && decodeReply(ctx, resp, &refusal) == nil && quotaMessage.MatchString(refusal.Message) {
			return resp.StatusCode, &QuotaError{Reset: parseReset(refusal.ResetUTC)}
		}
	}
	return resp.StatusCode, statusError(resp)
}

// Download exchanges a file ID for a signed link. A configured account always uses its
// bearer token. The content exchange does not use any account or application credentials.
// A nonzero reset reports the last allowance consumed by a successful POST. It is for later
// operations only and applies even if the content fetch fails.
func (c *Client) Download(ctx context.Context, fileID, limit int64, withAuth func(context.Context, func(context.Context) error) error) ([]byte, time.Time, error) {
	if fileID <= 0 {
		return nil, time.Time{}, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	var reply downloadReply
	for refreshed := false; ; refreshed = true {
		var token string
		var session *loginSession
		if c.creds.Username != "" {
			session = c.session.Load()
			if session == nil {
				var err error
				session, err = c.login(ctx, withAuth)
				if err != nil {
					return nil, time.Time{}, err
				}
				c.session.Store(session)
			}
			token = session.Token
		}
		status, err := c.postDownload(ctx, fileID, token, &reply)
		if session != nil && status == http.StatusUnauthorized {
			c.session.CompareAndSwap(session, nil)
			if !refreshed {
				continue
			}
		}
		if err != nil {
			return nil, time.Time{}, err
		}
		break
	}
	link, err := url.Parse(reply.Link)
	if err != nil || link.Scheme != "https" || link.Host != "www.opensubtitles.com" || link.User != nil || link.Fragment != "" {
		return nil, time.Time{}, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	var reset time.Time
	// The API reports downloads left as a number. Missing or malformed quota metadata
	// must neither signal exhaustion nor stop the signed fetch.
	if c.creds.Username != "" && string(reply.Remaining) == "0" {
		reset = parseReset(reply.ResetUTC)
	}
	data, err := c.fetchContent(ctx, link.String(), limit)
	return data, reset, err
}

func (c *Client) fetchContent(ctx context.Context, link string, limit int64) ([]byte, error) {
	req, err := newRequest(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req) //nolint:gosec // qualified HTTPS content origin, redirects disabled
	if err != nil {
		return nil, unreachable(ctx)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		failure := statusError(resp)
		switch resp.StatusCode {
		case http.StatusGone:
			failure.Failure = indexerhttp.Unreachable
		case http.StatusUnauthorized, http.StatusForbidden:
			failure.Failure = indexerhttp.InvalidResponse
		}
		return nil, failure
	}
	encoding := strings.Join(resp.Header.Values("Content-Encoding"), ",")
	if resp.Uncompressed || (encoding != "" && !strings.EqualFold(encoding, "identity")) {
		return nil, ErrPayload
	}
	data, err := readBody(resp, limit)
	switch {
	case errors.Is(err, errOversize):
		return nil, ErrPayload
	case err != nil:
		return nil, unreachable(ctx)
	case len(data) == 0 || !utf8.Valid(data):
		return nil, ErrPayload
	default:
		return data, nil
	}
}
