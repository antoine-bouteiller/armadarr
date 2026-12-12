// Package tmdb reads title metadata from The Movie Database API.
package tmdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrNotFound means TMDB does not know the requested resource.
var ErrNotFound = errors.New("TMDB resource not found")

// ExternalSource is the external ID namespace for a lookup.
type ExternalSource string

// Supported external ID namespaces.
const (
	IMDb ExternalSource = "imdb_id"
	TVDB ExternalSource = "tvdb_id"
)

// ExternalIDs are TMDB's links to other providers.
type ExternalIDs struct {
	IMDbID string `json:"imdb_id"`
	TVDBID int    `json:"tvdb_id"`
}

// AlternativeTitle is a TMDB alternate title.
type AlternativeTitle struct {
	Title string `json:"title"`
}

// Translation is a title's TMDB translation. Title or Name is empty when it keeps the original.
type Translation struct {
	Language string `json:"iso_639_1"`
	Region   string `json:"iso_3166_1"`
	Data     struct {
		Title    string `json:"title"`
		Name     string `json:"name"`
		Overview string `json:"overview"`
	} `json:"data"`
}

// Translations lists a title's TMDB translations.
type Translations struct {
	Translations []Translation `json:"translations"`
}

// ReleaseDate is the date of an individual release in a country.
type ReleaseDate struct {
	Date          string `json:"release_date"`
	Type          int    `json:"type"`
	Certification string `json:"certification"`
}

// RegionalReleases contains the movie's release dates by country.
type RegionalReleases struct {
	Results []struct {
		Region string        `json:"iso_3166_1"`
		Dates  []ReleaseDate `json:"release_dates"`
	} `json:"results"`
}

// MovieResult contains the movie fields returned by search and details.
type MovieResult struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	ReleaseDate string `json:"release_date"`
	PosterPath  string `json:"poster_path"`
	Overview    string `json:"overview"`
}

// SeriesResult contains the series fields returned by search and details.
type SeriesResult struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	FirstAirDate string `json:"first_air_date"`
	PosterPath   string `json:"poster_path"`
	Overview     string `json:"overview"`
}

// Movie is a TMDB movie detail record with the requested appended responses.
type Movie struct {
	MovieResult
	Runtime           int         `json:"runtime"`
	VoteAverage       float32     `json:"vote_average"`
	VoteCount         int         `json:"vote_count"`
	OriginalLanguage  string      `json:"original_language"`
	ExternalIDs       ExternalIDs `json:"external_ids"`
	AlternativeTitles struct {
		Titles []AlternativeTitle `json:"titles"`
	} `json:"alternative_titles"`
	ReleaseDates RegionalReleases `json:"release_dates"`
	Translations Translations     `json:"translations"`
}

// Series is a TMDB series detail record, without seasons or episodes.
type Series struct {
	SeriesResult
	EpisodeRunTime    []int       `json:"episode_run_time"`
	VoteAverage       float32     `json:"vote_average"`
	VoteCount         int         `json:"vote_count"`
	OriginalLanguage  string      `json:"original_language"`
	Status            string      `json:"status"`
	ExternalIDs       ExternalIDs `json:"external_ids"`
	AlternativeTitles struct {
		Results []AlternativeTitle `json:"results"`
	} `json:"alternative_titles"`
	Translations Translations `json:"translations"`
}

// FindResult lists the movies and series linked to an external ID.
type FindResult struct {
	Movies []MovieResult  `json:"movie_results"`
	Series []SeriesResult `json:"tv_results"`
}

// Client reads TMDB metadata. It is safe for concurrent use.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// New constructs a TMDB client for baseURL, including its /3 prefix.
func New(baseURL, token string) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), token: token, http: &http.Client{Timeout: 30 * time.Second}}
}

// Movie fetches movie details in language, such as "fr-FR", with alternative titles, release
// dates, external IDs and translations.
func (c *Client) Movie(ctx context.Context, id int, language string) (Movie, error) {
	var result Movie
	query := url.Values{"append_to_response": {"alternative_titles,release_dates,external_ids,translations"}, "language": {language}}
	err := c.get(ctx, "/movie/"+strconv.Itoa(id), query, &result)
	return result, err
}

// Series fetches series details in language with alternative titles, external IDs and translations.
func (c *Client) Series(ctx context.Context, id int, language string) (Series, error) {
	var result Series
	query := url.Values{"append_to_response": {"alternative_titles,external_ids,translations"}, "language": {language}}
	err := c.get(ctx, "/tv/"+strconv.Itoa(id), query, &result)
	return result, err
}

// SearchMovies returns TMDB's ranked movie results in language, optionally filtered by release year.
func (c *Client) SearchMovies(ctx context.Context, query string, year int, language string) ([]MovieResult, error) {
	var result struct {
		Results []MovieResult `json:"results"`
	}
	err := c.get(ctx, "/search/movie", searchQuery(query, "year", year, language), &result)
	return result.Results, err
}

// SearchSeries returns TMDB's ranked series results in language, optionally filtered by first-air year.
func (c *Client) SearchSeries(ctx context.Context, query string, year int, language string) ([]SeriesResult, error) {
	var result struct {
		Results []SeriesResult `json:"results"`
	}
	err := c.get(ctx, "/search/tv", searchQuery(query, "first_air_date_year", year, language), &result)
	return result.Results, err
}

func searchQuery(query, yearKey string, year int, language string) url.Values {
	params := url.Values{"query": {query}, "language": {language}}
	if year != 0 {
		params.Set(yearKey, strconv.Itoa(year))
	}
	return params
}

// Find fetches the titles linked to id in the given external provider.
func (c *Client) Find(ctx context.Context, source ExternalSource, id string) (FindResult, error) {
	var result FindResult
	err := c.get(ctx, "/find/"+url.PathEscape(id), url.Values{"external_source": {string(source)}}, &result)
	return result, err
}

func (c *Client) get(ctx context.Context, path string, query url.Values, result any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path+"?"+query.Encode(), nil)
	if err != nil {
		return fmt.Errorf("TMDB: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("TMDB: %w", err)
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusNotFound:
		return fmt.Errorf("TMDB %s: %w", path, ErrNotFound)
	case http.StatusOK:
	default:
		return fmt.Errorf("TMDB %s: HTTP %d", path, res.StatusCode)
	}
	if err := json.NewDecoder(res.Body).Decode(result); err != nil {
		return fmt.Errorf("decode TMDB %s: %w", path, err)
	}
	return nil
}
