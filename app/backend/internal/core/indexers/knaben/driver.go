// Package knaben maps Knaben to the indexer domain.
package knaben

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/knaben"
)

// Driver implements the Knaben indexer.
type Driver struct{}

var _ indexers.Driver = Driver{}

// Kind identifies this indexer.
func (Driver) Kind() indexers.Kind { return indexers.Knaben }

// UsesSolver allows Byparr: the site's requests carry no credentials.
func (Driver) UsesSolver(json.RawMessage) bool { return true }

// MinInterval returns the minimum spacing between Knaben calls.
func (Driver) MinInterval() time.Duration { return 0 }

// MediaKinds reports support for movies and series.
func (Driver) MediaKinds() []indexers.MediaKind {
	return []indexers.MediaKind{indexers.Movie, indexers.Series}
}

// Open validates the configuration without sending a request.
func (Driver) Open(_, _ json.RawMessage, client *http.Client) (indexers.Session, error) {
	return session{client: client}, nil
}

type session struct{ client *http.Client }

var (
	movieCategories  = []int{3000000, 3001000, 3002000, 3003000, 3004000, 3005000, 3006000, 3007000, 3008000}
	seriesCategories = []int{
		2000000, 2001000, 2002000, 2003000, 2004000, 2005000, 2006000, 2007000, 2008000,
		6000000, 6001000, 6002000, 6003000, 6004000, 6008000, // Anime
	}
)

func (s session) Search(ctx context.Context, query indexers.Query) ([]indexers.Release, error) {
	var terms string
	if len(query.Titles) > 0 {
		terms = strings.TrimSpace(query.Titles[0])
	}
	var categories []int
	switch query.MediaKind {
	case indexers.Movie:
		categories = movieCategories
		if terms != "" && query.Year > 0 {
			terms += fmt.Sprintf(" %d", query.Year)
		}
	case indexers.Series:
		categories = seriesCategories
		if terms != "" && query.Season > 0 {
			terms += fmt.Sprintf(" S%02d", query.Season)
			if query.Episode > 0 {
				terms += fmt.Sprintf("E%02d", query.Episode)
			}
		}
	}
	return s.list(ctx, terms, categories)
}

func (s session) Recent(ctx context.Context) ([]indexers.Release, error) {
	return s.list(ctx, "", slices.Concat(movieCategories, seriesCategories))
}

func (s session) list(ctx context.Context, terms string, categories []int) ([]indexers.Release, error) {
	hits, err := knaben.List(ctx, s.client, terms, categories)
	if err != nil {
		return nil, err
	}
	releases := make([]indexers.Release, 0, len(hits))
	for _, hit := range hits {
		release := indexers.Release{
			Title: hit.Title, InfoHash: indexerhttp.Hash(hit.Hash), SizeBytes: max(0, hit.Bytes),
			Seeders: count(hit.Seeders), Leechers: count(hit.Peers), PublishedAt: publishDate(hit.Date),
		}
		if validMagnet(hit.MagnetURL) {
			release.Magnet = hit.MagnetURL
		}
		// Knaben's LimeTorrents download links are unusable; only keep their magnets.
		if !strings.Contains(hit.TrackerID, "limetorrents") {
			if u, err := indexerhttp.URL(hit.Link); err == nil {
				release.TorrentURL = u.String()
			}
		}
		if strings.TrimSpace(release.Title) != "" && (release.Magnet != "" || release.TorrentURL != "") {
			releases = append(releases, release)
		}
	}
	return releases, nil
}

func (s session) Fetch(ctx context.Context, r indexers.Release) (indexers.Torrent, error) {
	if validMagnet(r.Magnet) {
		return indexers.Torrent{Magnet: r.Magnet}, nil
	}
	u, err := indexerhttp.URL(r.TorrentURL)
	if err != nil {
		return indexers.Torrent{}, &indexers.Error{Failure: indexers.InvalidResponse}
	}
	file, err := knaben.Download(ctx, s.client, u)
	return indexers.Torrent{File: file}, err
}

func validMagnet(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "magnet" && u.Host == "" && u.Query().Get("xt") != ""
}

func count(n *int) int {
	if n == nil || *n < 0 {
		return -1
	}
	return *n
}

func publishDate(date string) time.Time {
	if t, err := time.Parse(time.RFC3339, date); err == nil {
		return t.UTC()
	}
	// The upstream client treats dates without a zone as UTC+01:00.
	t, _ := time.Parse(time.RFC3339, date+"+01:00")
	return t.UTC()
}
