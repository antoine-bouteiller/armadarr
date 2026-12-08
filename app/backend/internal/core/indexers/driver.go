// Package indexers configures and queries release sources.
package indexers

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
)

// Kind identifies a built-in driver, not a configured instance.
type Kind string

// The v1 release sources.
const (
	EZTV         Kind = "eztv"
	Knaben       Kind = "knaben"
	LimeTorrents Kind = "limetorrents"
	Nyaa         Kind = "nyaa"
	YggReborn    Kind = "yggreborn"
	Torznab      Kind = "torznab"
)

// MediaKind selects movies or series.
type MediaKind string

// The media kinds a driver may search.
const (
	Movie  MediaKind = "movie"
	Series MediaKind = "series"
)

// Driver opens a site session without making a request.
type Driver interface {
	Kind() Kind
	MinInterval() time.Duration
	MediaKinds() []MediaKind
	Open(settings, secrets json.RawMessage, client *http.Client) (Session, error)
}

// Session translates calls to one configured source.
type Session interface {
	Search(context.Context, Query) ([]Release, error)
	Recent(context.Context) ([]Release, error)
	Fetch(context.Context, Release) (Torrent, error)
}

// Query carries identifiers and titles in preference order.
type Query struct {
	MediaKind       MediaKind
	Titles          []string
	Year            int
	TMDBID, TVDBID  int32
	IMDbID          string
	Season, Episode int
}

// Torrent contains a magnet or a downloaded torrent file.
type Torrent struct {
	Magnet string
	File   []byte
}

type (
	// Failure classifies an unsuccessful site call.
	Failure = indexerhttp.Failure
	// Error preserves the site's requested retry delay.
	Error = indexerhttp.Error
)

// Site failures used by all drivers.
const (
	Unreachable     = indexerhttp.Unreachable
	Unauthorized    = indexerhttp.Unauthorized
	RateLimited     = indexerhttp.RateLimited
	Blocked         = indexerhttp.Blocked
	InvalidResponse = indexerhttp.InvalidResponse
)
