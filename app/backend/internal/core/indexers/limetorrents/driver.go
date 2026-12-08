// Package limetorrents maps LimeTorrents to the indexer domain.
package limetorrents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/limetorrents"
)

// Driver implements the LimeTorrents indexer.
type Driver struct{}

// Settings optionally overrides the built-in mirror.
type Settings struct {
	URL string `json:"url"`
}

var _ indexers.Driver = Driver{}

// Kind identifies this indexer.
func (Driver) Kind() indexers.Kind { return indexers.LimeTorrents }

// UsesSolver allows Byparr: the site's requests carry no credentials.
func (Driver) UsesSolver(json.RawMessage) bool { return true }

// MinInterval returns the minimum spacing between LimeTorrents calls.
func (Driver) MinInterval() time.Duration { return 0 }

// MediaKinds reports support for movies and series.
func (Driver) MediaKinds() []indexers.MediaKind {
	return []indexers.MediaKind{indexers.Movie, indexers.Series}
}

// Open validates the configuration without sending a request.
func (Driver) Open(settings, _ json.RawMessage, client *http.Client) (indexers.Session, error) {
	var config Settings
	if len(settings) > 0 && json.Unmarshal(settings, &config) != nil {
		return nil, errors.New("invalid LimeTorrents settings")
	}
	if config.URL == "" {
		config.URL = limetorrents.DefaultURL
	}
	base, err := indexerhttp.URL(config.URL)
	if err != nil {
		return nil, err
	}
	return session{base: base, client: client}, nil
}

type session struct {
	base   *url.URL
	client *http.Client
}

func (s session) Search(ctx context.Context, query indexers.Query) ([]indexers.Release, error) {
	var terms string
	if len(query.Titles) > 0 {
		terms = strings.TrimSpace(query.Titles[0])
	}
	if terms != "" {
		switch {
		case query.MediaKind == indexers.Movie && query.Year > 0:
			terms += fmt.Sprintf(" %d", query.Year)
		case query.MediaKind == indexers.Series && query.Season > 0 && query.Episode > 0:
			terms += fmt.Sprintf(" S%02dE%02d", query.Season, query.Episode)
		}
	}
	return s.list(ctx, terms)
}

func (s session) Recent(ctx context.Context) ([]indexers.Release, error) {
	return s.list(ctx, "")
}

func (s session) list(ctx context.Context, terms string) ([]indexers.Release, error) {
	rows, err := limetorrents.List(ctx, s.client, s.base, terms)
	if err != nil {
		return nil, err
	}
	releases := make([]indexers.Release, 0, len(rows))
	for _, row := range rows {
		title := strings.ReplaceAll(row.Slug, "-", " ")
		if strings.TrimSpace(title) == "" || row.Details == "" {
			continue
		}
		releases = append(releases, indexers.Release{
			Title: title, DetailsURL: row.Details, SizeBytes: row.Size,
			Seeders: row.Seeds, Leechers: row.Peers, PublishedAt: row.Added,
		})
	}
	return releases, nil
}

func (s session) Fetch(ctx context.Context, r indexers.Release) (indexers.Torrent, error) {
	links, err := limetorrents.Details(ctx, s.client, s.base, r.DetailsURL)
	if err != nil {
		return indexers.Torrent{}, err
	}
	if links.Magnet != "" {
		return indexers.Torrent{Magnet: links.Magnet}, nil
	}
	if links.ITorrents == nil {
		return indexers.Torrent{}, &indexers.Error{Failure: indexers.InvalidResponse}
	}
	file, err := limetorrents.Download(ctx, s.client, links.ITorrents)
	return indexers.Torrent{File: file}, err
}
