package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// Kind identifies a driver, not a configured account.
type Kind string

// Subtitle provider driver kinds.
const (
	OpenSubtitlesCom Kind = "opensubtitlescom"
	Gestdown         Kind = "gestdown"
)

func driverPriority(kind Kind) int {
	if kind == OpenSubtitlesCom {
		return 0
	}
	return 1
}

// MediaKind identifies the title being searched.
type MediaKind string

// Supported media kinds.
const (
	Movie   MediaKind = "movie"
	Episode MediaKind = "episode"
)

// Driver opens a validated session without I/O.
type Driver interface {
	Kind() Kind
	MinInterval() time.Duration
	MediaKinds() []MediaKind
	Open(settings, secrets json.RawMessage, client *http.Client) (Session, error)
}

// Session translates one account's logical operations to upstream requests.
// Use the supplied client and operation context for every HTTP request.
type Session interface {
	Test(ctx context.Context) error
	Search(ctx context.Context, q Query) ([]Candidate, error)
	Download(ctx context.Context, c Candidate) ([]byte, error)
}

// Query carries catalog identity and the missing subtitle's language and forced flag.
type Query struct {
	Interactive bool
	MediaKind   MediaKind
	Title       string
	Year        int
	TMDBID      int32
	TVDBID      int32  // series ID; 0 when unknown
	IMDbID      string // movie or series IMDb ID
	Season      int    // episodes only; 0 is Specials
	Episode     int
	Language    string
	Forced      bool
	MovieHash   string
	SceneName   string
}

// Candidate binds a subtitle identity and download locator to its finding account.
// DownloadURI is server-only and is not part of the blocklist key.
type Candidate struct {
	ProviderID      int32
	Kind            Kind
	ID              string
	Language        string
	Forced          bool
	HearingImpaired bool
	ReleaseName     string
	HashMatch       bool
	DownloadURI     string
}

// Clients supplies application HTTP policies; only Gestdown may use Solving.
type Clients struct {
	Direct  *http.Client
	Solving *http.Client
}
