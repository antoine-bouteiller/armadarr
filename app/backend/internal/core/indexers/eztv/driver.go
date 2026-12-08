// Package eztv maps EZTV to the indexer domain.
package eztv

import (
	"context"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/eztv"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
)

// Driver implements the EZTV indexer.
type Driver struct{}

// Settings optionally overrides the built-in mirror.
type Settings struct {
	URL string `json:"url"`
}

var _ indexers.Driver = Driver{}

// Kind identifies this indexer.
func (Driver) Kind() indexers.Kind { return indexers.EZTV }

// UsesSolver allows Byparr: the site's requests carry no credentials.
func (Driver) UsesSolver(json.RawMessage) bool { return true }

// MinInterval returns the minimum spacing between EZTV calls.
func (Driver) MinInterval() time.Duration { return 0 }

// MediaKinds reports support for television series.
func (Driver) MediaKinds() []indexers.MediaKind { return []indexers.MediaKind{indexers.Series} }

// Open validates the configuration without sending a request.
func (Driver) Open(settings, _ json.RawMessage, client *http.Client) (indexers.Session, error) {
	var config Settings
	if len(settings) > 0 && json.Unmarshal(settings, &config) != nil {
		return nil, errors.New("invalid EZTV settings")
	}
	if config.URL == "" {
		config.URL = eztv.DefaultURL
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
	if terms != "" && query.Season > 0 && query.Episode > 0 {
		terms += fmt.Sprintf(" S%02dE%02d", query.Season, query.Episode)
	}
	return s.list(ctx, terms)
}

func (s session) Recent(ctx context.Context) ([]indexers.Release, error) {
	return s.list(ctx, "")
}

func (s session) list(ctx context.Context, terms string) ([]indexers.Release, error) {
	rows, err := eztv.List(ctx, s.client, s.base, terms)
	if err != nil {
		return nil, err
	}
	releases := make([]indexers.Release, 0, len(rows))
	for _, row := range rows {
		hash := magnetHash(row.Magnet)
		if strings.TrimSpace(row.Title) == "" || hash == "" {
			continue
		}
		releases = append(releases, indexers.Release{
			Title: row.Title, InfoHash: hash, Magnet: row.Magnet, DetailsURL: row.Details,
			SizeBytes: row.Size, Seeders: row.Seeds, Leechers: -1, PublishedAt: row.Uploaded,
		})
	}
	return releases, nil
}

func (session) Fetch(_ context.Context, r indexers.Release) (indexers.Torrent, error) {
	if magnetHash(r.Magnet) == "" {
		return indexers.Torrent{}, &indexers.Error{Failure: indexers.InvalidResponse}
	}
	return indexers.Torrent{Magnet: r.Magnet}, nil
}

func magnetHash(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "magnet" || u.Host != "" {
		return ""
	}
	const prefix = "urn:btih:"
	for _, xt := range u.Query()["xt"] {
		if !strings.HasPrefix(strings.ToLower(xt), prefix) {
			continue
		}
		hash := xt[len(prefix):]
		if normalized := indexerhttp.Hash(hash); normalized != "" {
			return normalized
		}
		if len(hash) == 32 {
			if decoded, err := base32.StdEncoding.DecodeString(strings.ToUpper(hash)); err == nil {
				return hex.EncodeToString(decoded)
			}
		}
	}
	return ""
}
