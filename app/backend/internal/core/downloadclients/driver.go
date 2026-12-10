// Package downloadclients defines download client settings, drivers, and queue items.
package downloadclients

import (
	"context"
	"encoding/json"
	"errors"
)

// Kind identifies a download client driver.
type Kind string

// KindQbittorrent identifies the qBittorrent driver.
const KindQbittorrent Kind = "qbittorrent"

// Driver opens sessions for a kind of download client.
type Driver interface {
	Kind() Kind
	// Open validates settings and secrets (nil when there are none) without doing I/O.
	Open(settings, secrets json.RawMessage) (Session, error)
}

// Session holds one client's connection state, such as a login cookie or a sync cursor.
type Session interface {
	// Poll returns the client's complete current queue. Calls never overlap.
	Poll(ctx context.Context) ([]Item, error)

	// The methods below may run during Poll and alongside each other.
	Pause(ctx context.Context, ids []string) error
	Resume(ctx context.Context, ids []string) error
	Delete(ctx context.Context, ids []string, deleteFiles bool) error
	Add(ctx context.Context, a Addition) error
	// Categories returns the client's category names, sorted.
	Categories(ctx context.Context) ([]string, error)
	// Files lists a completed item's files and the directory their names are relative to. It
	// reads the item's save path before and after the file list, and fails unless both reads
	// return the item completed at the same path. It opens no file.
	Files(ctx context.Context, id string) (Manifest, error)
}

// ManifestFile is one file of a download.
type ManifestFile struct {
	Name     string // relative to SavePath, including any torrent folder
	Size     int64
	Priority int
	Progress float64 // 0..1
}

// Manifest is the file list of one download.
type Manifest struct {
	SavePath string
	Files    []ManifestFile // empty while the client has no metadata for the download
}

// Addition is one torrent to add. Exactly one of Magnet and TorrentFile is set.
type Addition struct {
	Magnet      string
	TorrentFile []byte
	Category    string // empty for none
}

// ErrInvalidItemID is returned before any request for an id the driver cannot address.
var ErrInvalidItemID = errors.New("invalid item id")

// ErrorReason classifies a client failure independently of driver-specific error messages.
type ErrorReason int

// Client failure reasons.
const (
	Unreachable ErrorReason = iota + 1
	Unauthorized
	InvalidResponse
	Rejected // the client refused the request, such as an invalid or duplicate torrent
)

// Error wraps a client failure and gives its domain reason.
type Error struct {
	Reason ErrorReason
	Err    error
}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }
