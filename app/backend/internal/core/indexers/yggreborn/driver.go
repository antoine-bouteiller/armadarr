// Package yggreborn implements the YggReborn indexer.
package yggreborn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/yggreborn"
)

const (
	movieCategory  = "2000"
	seriesCategory = "5000"
)

type (
	// Driver opens sessions for the fixed YggReborn API.
	Driver struct{}
	// Secrets carries the required private tracker passkey.
	Secrets struct {
		Passkey string `json:"passkey"`
	}
)

var _ indexers.Driver = Driver{}

type session struct {
	client  *http.Client
	passkey string
}

// Kind returns the driver’s configuration kind.
func (Driver) Kind() indexers.Kind { return indexers.YggReborn }

// MinInterval returns the minimum request spacing.
func (Driver) MinInterval() time.Duration { return 2100 * time.Millisecond }

// MediaKinds lists the media supported by the driver.
func (Driver) MediaKinds() []indexers.MediaKind {
	return []indexers.MediaKind{indexers.Movie, indexers.Series}
}

// Open validates configuration without making a request.
func (Driver) Open(_, rawSecrets json.RawMessage, client *http.Client) (indexers.Session, error) {
	var secrets Secrets
	if len(rawSecrets) > 0 && json.Unmarshal(rawSecrets, &secrets) != nil {
		return nil, errors.New("invalid YggReborn secrets")
	}
	if strings.TrimSpace(secrets.Passkey) == "" {
		return nil, errors.New("YggReborn passkey is required")
	}
	return &session{client: client, passkey: secrets.Passkey}, nil
}

func (s *session) Search(ctx context.Context, query indexers.Query) ([]indexers.Release, error) {
	category := movieCategory
	if query.MediaKind == indexers.Series {
		category = seriesCategory
	}
	var terms string
	if len(query.Titles) > 0 {
		terms = query.Titles[0]
		if query.MediaKind == indexers.Movie && query.Year > 0 {
			terms += fmt.Sprintf(" %d", query.Year)
		}
		if query.MediaKind == indexers.Series && query.Season > 0 {
			terms += fmt.Sprintf(" S%02d", query.Season)
			if query.Episode > 0 {
				terms += fmt.Sprintf("E%02d", query.Episode)
			}
		}
	}
	return s.list(ctx, category, terms)
}

func (s *session) Recent(ctx context.Context) ([]indexers.Release, error) {
	return s.list(ctx, movieCategory+","+seriesCategory, "")
}

func (s *session) list(ctx context.Context, category, terms string) ([]indexers.Release, error) {
	rows, err := yggreborn.List(ctx, s.client, s.passkey, category, terms)
	if err != nil {
		return nil, err
	}
	releases := make([]indexers.Release, 0, len(rows))
	for _, row := range rows {
		if strings.TrimSpace(row.Title) == "" {
			continue
		}
		target := yggreborn.Enclosure(row.Enclosure)
		if target == nil {
			continue
		}
		releases = append(releases, indexers.Release{Title: row.Title, TorrentURL: target.String(), InfoHash: indexerhttp.Hash(row.InfoHash), SizeBytes: row.SizeBytes, Seeders: row.Seeders, Leechers: row.Leechers, PublishedAt: row.PubDate})
	}
	return releases, nil
}

func (s *session) Fetch(ctx context.Context, r indexers.Release) (indexers.Torrent, error) {
	data, err := yggreborn.Download(ctx, s.client, r.TorrentURL)
	return indexers.Torrent{File: data}, err
}
