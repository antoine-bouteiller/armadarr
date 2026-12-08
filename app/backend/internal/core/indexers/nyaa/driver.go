// Package nyaa implements the Nyaa.si indexer.
package nyaa

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/nyaa"
)

// Driver opens sessions for Nyaa.si or a compatible mirror.
type Driver struct{}

var _ indexers.Driver = Driver{}

// Settings selects the mirror and RSS filters.
type Settings struct {
	URL      string `json:"url"`
	Category string `json:"category"`
	Filter   int    `json:"filter"`
}

// Category is a named Nyaa.si picker option.
type Category struct{ ID, Label string }

var categories = []Category{
	{"0_0", "All categories"},
	{"1_0", "Anime"},
	{"1_1", "Anime - Anime Music Video"},
	{"1_2", "Anime - English-translated"},
	{"1_3", "Anime - Non-English-translated"},
	{"1_4", "Anime - Raw"},
	{"2_0", "Audio"},
	{"2_1", "Audio - Lossless"},
	{"2_2", "Audio - Lossy"},
	{"3_0", "Literature"},
	{"3_1", "Literature - English-translated"},
	{"3_2", "Literature - Non-English-translated"},
	{"3_3", "Literature - Lossy"},
	{"4_0", "Live Action"},
	{"4_1", "Live Action - English"},
	{"4_2", "Live Action - Idol/PV"},
	{"4_3", "Live Action - Non-English"},
	{"4_4", "Live Action - Raw"},
	{"5_0", "Pictures"},
	{"5_1", "Pictures - Graphics"},
	{"5_2", "Pictures - Photos"},
	{"6_0", "Software"},
	{"6_1", "Software - Applications"},
	{"6_2", "Software - Games"},
}

// Categories returns the fixed category picker options from the Nyaa.si definition.
func Categories() []Category { return slices.Clone(categories) }

type session struct {
	client   *http.Client
	base     *url.URL
	category string
	filter   int
}

// Kind returns the driver’s configuration kind.
func (Driver) Kind() indexers.Kind { return indexers.Nyaa }

// UsesSolver allows Byparr: the site's requests carry no credentials.
func (Driver) UsesSolver(json.RawMessage) bool { return true }

// MinInterval returns the minimum request spacing.
func (Driver) MinInterval() time.Duration { return 2 * time.Second }

// MediaKinds lists the media supported by the driver.
func (Driver) MediaKinds() []indexers.MediaKind {
	return []indexers.MediaKind{indexers.Movie, indexers.Series}
}

// Open validates configuration without making a request.
func (Driver) Open(raw, _ json.RawMessage, client *http.Client) (indexers.Session, error) {
	var settings Settings
	if len(raw) > 0 && json.Unmarshal(raw, &settings) != nil {
		return nil, errors.New("invalid Nyaa settings")
	}
	if settings.URL == "" {
		settings.URL = nyaa.DefaultURL
	}
	base, err := indexerhttp.URL(settings.URL)
	if err != nil {
		return nil, err
	}
	if settings.Category == "" {
		settings.Category = "0_0"
	}
	if !slices.ContainsFunc(categories, func(c Category) bool { return c.ID == settings.Category }) {
		return nil, errors.New("invalid Nyaa category")
	}
	if settings.Filter < 0 || settings.Filter > 2 {
		return nil, errors.New("invalid Nyaa filter")
	}
	return &session{client: client, base: base, category: settings.Category, filter: settings.Filter}, nil
}

func (s *session) Search(ctx context.Context, query indexers.Query) ([]indexers.Release, error) {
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
	return s.list(ctx, terms)
}

func (s *session) Recent(ctx context.Context) ([]indexers.Release, error) { return s.list(ctx, "") }

func (s *session) list(ctx context.Context, terms string) ([]indexers.Release, error) {
	rows, err := nyaa.List(ctx, s.client, s.base, terms, s.category, s.filter)
	if err != nil {
		return nil, err
	}
	releases := make([]indexers.Release, 0, len(rows))
	for _, row := range rows {
		if strings.TrimSpace(row.Title) == "" {
			continue
		}
		target := s.torrentURL(row.Link)
		if target == nil {
			continue
		}
		published, _ := mail.ParseDate(strings.TrimSpace(row.PubDate))
		releases = append(releases, indexers.Release{
			Title: row.Title, TorrentURL: target.String(), InfoHash: indexerhttp.Hash(row.InfoHash), SizeBytes: sizeBytes(row.Size),
			Seeders: peerCount(row.Seeders), Leechers: peerCount(row.Leechers), PublishedAt: published.UTC(),
		})
	}
	return releases, nil
}

func (s *session) torrentURL(raw string) *url.URL {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	target, err := s.base.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil
	}
	target, err = indexerhttp.URL(target.String())
	if err != nil {
		return nil
	}
	return target
}

func (s *session) Fetch(ctx context.Context, release indexers.Release) (indexers.Torrent, error) {
	target := s.torrentURL(release.TorrentURL)
	if target == nil {
		return indexers.Torrent{}, &indexers.Error{Failure: indexers.InvalidResponse}
	}
	body, err := nyaa.Download(ctx, s.client, target)
	return indexers.Torrent{File: body}, err
}

func peerCount(raw string) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 0 {
		return -1
	}
	return n
}

func sizeBytes(raw string) int64 {
	fields := strings.Fields(raw)
	if len(fields) != 2 {
		return 0
	}
	if fields[1] == "B" || fields[1] == "Bytes" || fields[1] == "Byte" {
		n, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			return 0
		}
		return max(0, n)
	}
	power := slices.Index([]string{"KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}, fields[1])
	if power < 0 {
		return 0
	}
	n, err := strconv.ParseFloat(fields[0], 64)
	bytes := math.Round(math.Ldexp(n, 10*(power+1)))
	if err != nil || !(bytes >= 0 && bytes < math.MaxInt64) {
		return 0
	}
	return int64(bytes)
}
