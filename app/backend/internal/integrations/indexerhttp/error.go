package indexerhttp

import "time"

// Failure classifies a site failure without exposing its request.
type Failure string

// Failure values match indexer_call_failure in storage.
const (
	Unreachable     Failure = "unreachable"
	Unauthorized    Failure = "unauthorized"
	RateLimited     Failure = "rate_limited"
	Blocked         Failure = "blocked"
	InvalidResponse Failure = "invalid_response"
)

// Error carries a safe failure code and the delay requested by the site.
type Error struct {
	Failure    Failure
	RetryAfter time.Duration
	Err        error
}

// Error omits the underlying cause because site errors may contain credentialed URLs.
func (e *Error) Error() string { return string(e.Failure) }
func (e *Error) Unwrap() error { return e.Err }
