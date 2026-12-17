package providers

import (
	"errors"
	"net"
	"net/url"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
)

// Failure classifies a subtitle provider call in PostgreSQL.
type Failure string

// Provider failure categories.
const (
	Unreachable     Failure = "unreachable"
	Unauthorized    Failure = "unauthorized"
	RateLimited     Failure = "rate_limited"
	QuotaExceeded   Failure = "quota_exceeded"
	Blocked         Failure = "blocked"
	InvalidResponse Failure = "invalid_response"
)

// Error is a driver failure. QuotaReset is only for a verified OpenSubtitles.com exhaustion
// with a qualified absolute reset time. A zero reset never starts a quota skip.
type Error struct {
	Failure    Failure
	RetryAfter time.Duration
	Err        error
	QuotaReset time.Time
}

// Error omits the cause, which may contain sensitive upstream data.
func (e *Error) Error() string { return string(e.Failure) }

// Unwrap is available to the driver. Providers does not return raw driver causes to callers.
func (e *Error) Unwrap() error { return e.Err }

// PayloadError rejects the subtitle body itself, not the surrounding download API exchange.
// Drivers use this for oversized on-wire bodies or undecodable bytes. The domain separately
// validates the decoded bytes. Payload rejection is not an account health failure.
type PayloadError struct {
	Err error
}

func (e *PayloadError) Error() string { return string(InvalidResponse) }

// Unwrap exposes the driver-local payload rejection cause.
func (e *PayloadError) Unwrap() error { return e.Err }

// Keep causes out of returned errors and call history, including failures from the supplied transport.
func safeFailure(err error) *Error {
	if err == nil {
		return nil
	}
	var payload *PayloadError
	if errors.As(err, &payload) {
		return &Error{Failure: InvalidResponse}
	}
	var failure *Error
	if errors.As(err, &failure) && failure != nil {
		switch failure.Failure {
		case Unreachable, Unauthorized, RateLimited, Blocked, InvalidResponse, QuotaExceeded:
			return &Error{Failure: failure.Failure, RetryAfter: failure.RetryAfter, QuotaReset: failure.QuotaReset}
		}
	}
	var transport *indexerhttp.Error
	if errors.As(err, &transport) && transport != nil {
		switch transport.Failure {
		case indexerhttp.Unreachable, indexerhttp.Unauthorized, indexerhttp.RateLimited, indexerhttp.Blocked, indexerhttp.InvalidResponse:
			return &Error{Failure: Failure(transport.Failure), RetryAfter: transport.RetryAfter}
		}
	}
	var network net.Error
	var request *url.Error
	if errors.As(err, &network) || errors.As(err, &request) {
		return &Error{Failure: Unreachable}
	}
	return &Error{Failure: InvalidResponse}
}
