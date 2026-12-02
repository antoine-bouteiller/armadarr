package qbittorrent

import "fmt"

// ErrorReason classifies why a request to qBittorrent failed.
type ErrorReason int

const (
	// Unreachable means no response arrived: the connection failed, timed out or was cancelled.
	Unreachable ErrorReason = iota + 1
	// Unauthorized means the credentials were refused, or the session was refused after a new login.
	Unauthorized
	// InvalidResponse means qBittorrent answered with an unexpected status or body.
	InvalidResponse
	// Rejected means qBittorrent refused the request, such as an invalid or duplicate torrent.
	Rejected
)

func (r ErrorReason) String() string {
	switch r {
	case Unreachable:
		return "unreachable"
	case Unauthorized:
		return "unauthorized"
	case InvalidResponse:
		return "invalid response"
	case Rejected:
		return "rejected"
	default:
		return fmt.Sprintf("reason(%d)", int(r))
	}
}

// Error is the only error type the client returns. Its text never contains a response body,
// a password or the configured URL.
type Error struct {
	Reason ErrorReason
	Err    error
}

func (e *Error) Error() string { return "qbittorrent " + e.Reason.String() + ": " + e.Err.Error() }

func (e *Error) Unwrap() error { return e.Err }
