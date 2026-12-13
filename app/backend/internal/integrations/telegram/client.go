// Package telegram sends notifications through the Telegram Bot API.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client sends messages to one Telegram chat.
type Client struct {
	http   http.Client
	url    string
	chatID string
	redact *strings.Replacer
}

// New creates a client for the configured bot and chat without contacting Telegram.
func New(botToken, chatID string, client *http.Client) *Client {
	escapedToken := url.PathEscape(botToken)
	adapter := &Client{
		url:    "https://api.telegram.org/bot" + escapedToken + "/sendMessage",
		chatID: chatID,
	}
	if botToken != "" {
		const redacted = "[redacted]"
		adapter.redact = strings.NewReplacer(adapter.url, redacted, botToken, redacted, escapedToken, redacted, url.QueryEscape(botToken), redacted)
	}
	if client != nil {
		adapter.http = *client
	}
	adapter.http.Timeout = 10 * time.Second
	adapter.http.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return adapter
}

// Refusal is a non-rate-limited client error returned by Telegram.
type Refusal struct {
	Status      int
	Description string
}

func (r *Refusal) Error() string {
	return fmt.Sprintf("telegram refused the message (HTTP %d)", r.Status)
}

// Send delivers a plain-text message to the configured chat.
func (c *Client) Send(ctx context.Context, text string) error {
	body, _ := json.Marshal(struct {
		ChatID string `json:"chat_id"`
		Text   string `json:"text"`
	}{ChatID: c.chatID, Text: text})

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		delay, err := c.attempt(ctx, body)
		if err != nil || delay == 0 {
			return err
		}

		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
	}
}

// attempt returns a positive delay only for a retryable rate limit.
func (c *Client) attempt(ctx context.Context, body []byte) (time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return 0, errors.New("could not construct Telegram request")
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return 0, safeRequestError(err)
	}
	defer resp.Body.Close()

	status := resp.StatusCode
	refused := status/100 == 4 && status != http.StatusTooManyRequests
	var fields map[string]json.RawMessage
	if status/100 == 2 || status/100 == 4 {
		// A Telegram message response is small; don't read an unbounded body.
		const maxResponseBytes = 64 << 10
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
		if err != nil {
			return 0, safeRequestError(err)
		}
		if len(data) <= maxResponseBytes && json.Unmarshal(data, &fields) != nil {
			fields = nil
		}
	}

	switch {
	case status == http.StatusTooManyRequests:
		var params map[string]json.RawMessage
		var seconds int64
		if json.Unmarshal(fields["parameters"], &params) == nil && json.Unmarshal(params["retry_after"], &seconds) == nil &&
			seconds > 0 && seconds <= math.MaxInt64/int64(time.Second) {
			return time.Duration(seconds) * time.Second, nil
		}
	case refused:
		refusal := &Refusal{Status: status}
		if json.Unmarshal(fields["description"], &refusal.Description) == nil && c.redact != nil {
			refusal.Description = c.redact.Replace(refusal.Description)
		}
		return 0, refusal
	case status/100 == 2 && bytes.Equal(fields["ok"], []byte("true")):
		return 0, nil
	}
	return 0, fmt.Errorf("telegram did not accept the message (HTTP %d)", status)
}

// Never return a net/http or transport error verbatim: it can contain the
// credential-bearing request URL, a malformed redirect Location, or body text.
func safeRequestError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return errors.New("telegram request failed")
	}
}
