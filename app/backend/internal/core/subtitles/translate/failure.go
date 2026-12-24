package translate

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"
)

// Failure classifies a translation call in PostgreSQL.
type Failure string

// Translation failure categories.
const (
	Unreachable     Failure = "unreachable"
	Unauthorized    Failure = "unauthorized"
	RateLimited     Failure = "rate_limited"
	Blocked         Failure = "blocked"
	InvalidResponse Failure = "invalid_response"
)

// ErrLimit means every enabled provider is rate limited or in backoff.
var ErrLimit = errors.New("every translation provider is limited or unavailable")

// errOversize rejects a cue before any request is sent.
var errOversize = errors.New("cue line exceeds Google web request size")

// callError classifies a provider failure. Its cause must not carry cue text or upstream data.
type callError struct {
	failure    Failure
	status     int // the HTTP status, if it caused the failure
	retryAfter time.Duration
	content    bool // only the translated text is unusable, so the provider stays healthy
	err        error
}

func (e *callError) Error() string { return e.err.Error() }
func (e *callError) Unwrap() error { return e.err }

// noReply reports a timeout or a connection failure.
func (e *callError) noReply() bool { return e.failure == Unreachable && e.status == 0 }

func invalidResponse(message string) error {
	return &callError{failure: InvalidResponse, err: errors.New(message)}
}

func invalidContent(message string) error {
	return &callError{failure: InvalidResponse, content: true, err: errors.New(message)}
}

func statusError(status int, headers http.Header) error {
	failure := &callError{failure: InvalidResponse, status: status, err: fmt.Errorf("unexpected HTTP status %d", status)}
	switch {
	case status == http.StatusTooManyRequests:
		failure.failure, failure.err = RateLimited, ErrLimit
		failure.retryAfter = retryAfter(headers.Get("Retry-After"))
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		failure.failure = Unauthorized
	case status >= http.StatusInternalServerError:
		failure.failure = Unreachable
	}
	return failure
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
