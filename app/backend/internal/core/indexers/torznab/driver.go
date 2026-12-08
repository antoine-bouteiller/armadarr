// Package torznab implements configurable Torznab feeds.
package torznab

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/torznab"
)

// Driver opens sessions for operator-configured Torznab feeds.
type Driver struct{}

var _ indexers.Driver = Driver{}

// Settings identifies the Torznab feed and its optional category filters.
type Settings struct {
	URL              string `json:"url"`
	MovieCategories  []int  `json:"movie_categories"`
	SeriesCategories []int  `json:"series_categories"`
	UseByparr        bool   `json:"use_byparr"`
}

// Secrets carries the optional feed API key.
type Secrets struct {
	APIKey string `json:"api_key"`
}

type session struct {
	client         *http.Client
	base           *url.URL
	apiKey         string
	movies, series []int
	mu             sync.Mutex
	caps           *torznab.Capabilities
}

// Kind returns the driver’s configuration kind.
func (Driver) Kind() indexers.Kind { return indexers.Torznab }

// MinInterval returns the minimum request spacing.
func (Driver) MinInterval() time.Duration { return 0 }

// MediaKinds lists the media supported by the driver.
func (Driver) MediaKinds() []indexers.MediaKind {
	return []indexers.MediaKind{indexers.Movie, indexers.Series}
}

// UsesSolver reports whether the operator let this feed's requests, API key included, reach Byparr.
func (Driver) UsesSolver(rawSettings json.RawMessage) bool {
	var settings Settings
	return json.Unmarshal(rawSettings, &settings) == nil && settings.UseByparr
}

// Open validates configuration without making a request.
func (Driver) Open(rawSettings, rawSecrets json.RawMessage, client *http.Client) (indexers.Session, error) {
	var settings Settings
	if len(rawSettings) > 0 && json.Unmarshal(rawSettings, &settings) != nil {
		return nil, errors.New("invalid Torznab settings")
	}
	var secrets Secrets
	if len(rawSecrets) > 0 && json.Unmarshal(rawSecrets, &secrets) != nil {
		return nil, errors.New("invalid Torznab secrets")
	}
	base, err := indexerhttp.URL(settings.URL)
	if err != nil {
		return nil, err
	}
	return &session{client: client, base: base, apiKey: secrets.APIKey, movies: settings.MovieCategories, series: settings.SeriesCategories}, nil
}

func requestURL(base *url.URL, apiKey string, params url.Values) *url.URL {
	target := *base
	values := target.Query()
	// Keep feed-specific parameters, not stale search terms or categories from the configured URL.
	for key := range values {
		switch strings.ToLower(key) {
		case "t", "q", "cat", "imdbid", "tvdbid", "tmdbid", "season", "ep", "extended":
			values.Del(key)
		}
	}
	for key, value := range params {
		values[key] = value
	}
	if apiKey != "" {
		values.Set("apikey", apiKey)
	}
	target.RawQuery = values.Encode()
	return &target
}

func loadCaps(ctx context.Context, client *http.Client, base *url.URL, apiKey string) (torznab.Capabilities, error) {
	return torznab.Caps(ctx, client, requestURL(base, apiKey, url.Values{"t": {"caps"}}))
}

func (s *session) capabilities(ctx context.Context) (torznab.Capabilities, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.caps != nil {
		return *s.caps, nil
	}
	caps, err := loadCaps(ctx, s.client, s.base, s.apiKey)
	if err == nil {
		s.caps = &caps
	}
	return caps, err
}

func (s *session) Search(ctx context.Context, query indexers.Query) ([]indexers.Release, error) {
	caps, err := s.capabilities(ctx)
	if err != nil {
		return nil, err
	}
	mode, endpoint, categories := caps.Movie, "movie", s.movies
	if query.MediaKind == indexers.Series {
		mode, endpoint, categories = caps.TV, "tvsearch", s.series
	}
	params := url.Values{"t": {"search"}, "extended": {"1"}}
	if !addIdentifiers(params, mode, query) {
		if len(query.Titles) > 0 && query.Titles[0] != "" {
			params.Set("q", query.Titles[0])
		}
	} else {
		params.Set("t", endpoint)
	}
	if len(categories) > 0 {
		ids := make([]string, 0, len(categories))
		for _, id := range categories {
			ids = append(ids, strconv.Itoa(id))
		}
		params.Set("cat", strings.Join(ids, ","))
	}
	return s.list(ctx, params)
}

func addIdentifiers(params url.Values, mode torznab.SearchMode, query indexers.Query) bool {
	if !strings.EqualFold(mode.Available, "yes") {
		return false
	}
	supported := make(map[string]bool)
	for value := range strings.SplitSeq(mode.SupportedParams, ",") {
		supported[strings.ToLower(strings.TrimSpace(value))] = true
	}
	if imdb := strings.TrimPrefix(strings.ToLower(query.IMDbID), "tt"); imdb != "" && supported["imdbid"] {
		params.Set("imdbid", imdb)
	}
	if query.TMDBID > 0 && supported["tmdbid"] {
		params.Set("tmdbid", strconv.FormatInt(int64(query.TMDBID), 10))
	}
	if query.TVDBID > 0 && supported["tvdbid"] {
		params.Set("tvdbid", strconv.FormatInt(int64(query.TVDBID), 10))
	}
	if !params.Has("imdbid") && !params.Has("tmdbid") && !params.Has("tvdbid") {
		return false
	}
	if query.MediaKind == indexers.Series {
		if query.Season > 0 && supported["season"] {
			params.Set("season", strconv.Itoa(query.Season))
		}
		if query.Episode > 0 && supported["ep"] {
			params.Set("ep", strconv.Itoa(query.Episode))
		}
	}
	return true
}

func (s *session) Recent(ctx context.Context) ([]indexers.Release, error) {
	return s.list(ctx, url.Values{"t": {"search"}, "extended": {"1"}})
}

func (s *session) list(ctx context.Context, params url.Values) ([]indexers.Release, error) {
	items, err := torznab.List(ctx, s.client, requestURL(s.base, s.apiKey, params))
	if err != nil {
		return nil, err
	}
	releases := make([]indexers.Release, 0, len(items))
	for _, item := range items {
		if strings.TrimSpace(item.Title) == "" {
			continue
		}
		var torrent string
		if target := s.enclosure(item.Enclosure); target != nil {
			torrent = target.String()
		}
		magnet := magnetURL(item.Magnet)
		if magnet == "" && torrent == "" {
			continue
		}
		releases = append(releases, indexers.Release{Title: item.Title, TorrentURL: torrent, Magnet: magnet, InfoHash: indexerhttp.Hash(item.InfoHash), SizeBytes: item.SizeBytes, Seeders: item.Seeders, Leechers: item.Leechers, PublishedAt: item.PubDate})
	}
	return releases, nil
}

func magnetURL(raw string) string {
	target, err := url.Parse(raw)
	if err == nil && target.Scheme == "magnet" && target.Query().Get("xt") != "" {
		return raw
	}
	return ""
}

func (s *session) enclosure(raw string) *url.URL {
	target := torznab.Enclosure(s.base, raw)
	if target == nil || torznab.SameOrigin(s.base, target) {
		return target
	}
	// For an authenticated feed the enclosure can hide the key in a path or opaque parameter.
	if s.apiKey != "" {
		return nil
	}
	target, err := indexerhttp.URL(target.String())
	if err != nil {
		return nil
	}
	return target
}

func (s *session) Fetch(ctx context.Context, r indexers.Release) (indexers.Torrent, error) {
	if magnet := magnetURL(r.Magnet); magnet != "" {
		return indexers.Torrent{Magnet: magnet}, nil
	}
	target := s.enclosure(r.TorrentURL)
	if target == nil {
		return indexers.Torrent{}, &indexers.Error{Failure: indexers.InvalidResponse}
	}
	data, err := torznab.Download(ctx, s.client, target)
	return indexers.Torrent{File: data}, err
}

// Category is a named movie or TV option advertised by a feed.
type Category struct {
	ID    int32
	Label string
}

// Categories reads the movie and TV category picker options from the configured feed.
func Categories(ctx context.Context, client *http.Client, rawURL, apiKey string) (movies, series []Category, err error) {
	base, err := indexerhttp.URL(rawURL)
	if err != nil {
		return nil, nil, err
	}
	caps, err := loadCaps(ctx, client, base, apiKey)
	if err != nil {
		return nil, nil, err
	}
	for _, root := range caps.Categories {
		switch root.ID {
		case "2000":
			movies = appendCategories(movies, root, "Movies")
		case "5000":
			series = appendCategories(series, root, "TV")
		}
	}
	return movies, series, nil
}

func appendCategories(categories []Category, root torznab.Category, defaultName string) []Category {
	name := strings.TrimSpace(root.Name)
	if name != "" {
		id, _ := strconv.ParseInt(root.ID, 10, 32)
		categories = append(categories, Category{ID: int32(id), Label: name})
	} else {
		name = defaultName
	}
	for _, child := range root.Children {
		label := strings.TrimSpace(child.Name)
		id, err := strconv.ParseInt(child.ID, 10, 32)
		if err == nil && id > 0 && label != "" {
			categories = append(categories, Category{ID: int32(id), Label: name + " › " + label})
		}
	}
	return categories
}
