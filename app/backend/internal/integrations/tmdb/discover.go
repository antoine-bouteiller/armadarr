package tmdb

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
)

// MediaType is TMDB's media type for a mixed result.
type MediaType string

// Supported result types.
const (
	MediaMovie  MediaType = "movie"
	MediaSeries MediaType = "tv"
	MediaPerson MediaType = "person"
)

// Result is a movie, series, or person returned in a list or credits.
type Result struct {
	Type         MediaType `json:"media_type"`
	ID           int32     `json:"id"`
	Title        string    `json:"title"`
	Name         string    `json:"name"`
	ReleaseDate  string    `json:"release_date"`
	FirstAirDate string    `json:"first_air_date"`
	PosterPath   string    `json:"poster_path"`
	ProfilePath  string    `json:"profile_path"`
	Popularity   float64   `json:"popularity"`
	Adult        bool      `json:"adult"`
}

// List identifies one of the Discover lists.
type List string

// Supported Discover lists.
const (
	Trending       List = "/trending/all/week"
	PopularMovies  List = "/movie/popular"
	PopularSeries  List = "/tv/popular"
	UpcomingMovies List = "/movie/upcoming"
)

// List reads the first page of a Discover list.
func (c *Client) List(ctx context.Context, list List, language string) ([]Result, error) {
	return c.firstPage(ctx, string(list), url.Values{"language": {language}})
}

// SearchMulti returns the first ranked page of movies, series, and people.
func (c *Client) SearchMulti(ctx context.Context, query, language string) ([]Result, error) {
	return c.firstPage(ctx, "/search/multi", url.Values{"query": {query}, "language": {language}})
}

func (c *Client) firstPage(ctx context.Context, path string, query url.Values) ([]Result, error) {
	query.Set("page", "1")
	var page struct {
		Results []Result `json:"results"`
	}
	err := c.get(ctx, path, query, &page)
	return page.Results, err
}

// Person is a person and their credited cast and crew titles.
type Person struct {
	Name            string `json:"name"`
	CombinedCredits struct {
		Cast []Result `json:"cast"`
		Crew []Result `json:"crew"`
	} `json:"combined_credits"`
}

// Person fetches a person's details and combined credits in one call.
func (c *Client) Person(ctx context.Context, id int32, language string) (Person, error) {
	var person Person
	err := c.get(ctx, "/person/"+strconv.FormatInt(int64(id), 10), url.Values{"language": {language}, "append_to_response": {"combined_credits"}}, &person)
	return person, err
}

// Credit describes a person credited on a title.
type Credit struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Job         string `json:"job"`
	Character   string `json:"character"`
	ProfilePath string `json:"profile_path"`
	Order       int    `json:"order"`
	Roles       []struct {
		Character string `json:"character"`
	} `json:"roles"`
}

// TitleDetails is the detail record for a movie or series with its appended endpoints.
type TitleDetails struct {
	Result
	OriginalTitle    string  `json:"original_title"`
	OriginalName     string  `json:"original_name"`
	Overview         string  `json:"overview"`
	Tagline          string  `json:"tagline"`
	BackdropPath     string  `json:"backdrop_path"`
	OriginalLanguage string  `json:"original_language"`
	Runtime          int32   `json:"runtime"`
	EpisodeRunTime   []int32 `json:"episode_run_time"`
	VoteAverage      float32 `json:"vote_average"`
	VoteCount        int32   `json:"vote_count"`
	Status           string  `json:"status"`
	Budget           int64   `json:"budget"`
	Revenue          int64   `json:"revenue"`
	LastAirDate      string  `json:"last_air_date"`
	NextEpisode      struct {
		AirDate string `json:"air_date"`
	} `json:"next_episode_to_air"`
	IMDbID              string      `json:"imdb_id"`
	ExternalIDs         ExternalIDs `json:"external_ids"`
	Genres              []Named     `json:"genres"`
	Companies           []Named     `json:"production_companies"`
	Networks            []Named     `json:"networks"`
	ProductionCountries []struct {
		Code string `json:"iso_3166_1"`
	} `json:"production_countries"`
	CreatedBy []Credit `json:"created_by"`
	Credits   struct {
		Cast []Credit `json:"cast"`
		Crew []Credit `json:"crew"`
	} `json:"credits"`
	AggregateCredits struct {
		Cast []Credit `json:"cast"`
	} `json:"aggregate_credits"`
	ReleaseDates   RegionalReleases `json:"release_dates"`
	ContentRatings struct {
		Results []struct {
			Region string `json:"iso_3166_1"`
			Rating string `json:"rating"`
		} `json:"results"`
	} `json:"content_ratings"`
	Videos struct {
		Results []Video `json:"results"`
	} `json:"videos"`
	Recommendations struct {
		Results []Result `json:"results"`
	} `json:"recommendations"`
	Similar struct {
		Results []Result `json:"results"`
	} `json:"similar"`
	Translations Translations `json:"translations"`
}

// Named is a named TMDB entity, such as a genre or network.
type Named struct {
	Name string `json:"name"`
}

// Video is a trailer, teaser, or other video attached to a title.
type Video struct {
	Language string `json:"iso_639_1"`
	Site     string `json:"site"`
	Type     string `json:"type"`
	Key      string `json:"key"`
	Official bool   `json:"official"`
}

// TitleSummary reads plain movie or series details without appended endpoints.
func (c *Client) TitleSummary(ctx context.Context, kind MediaType, id int32, language string) (Result, error) {
	var result Result
	query := url.Values{"language": {language}}
	err := c.get(ctx, "/"+string(kind)+"/"+strconv.FormatInt(int64(id), 10), query, &result)
	result.Type = kind
	return result, err
}

// Title reads the localized title page plus all its appended endpoints in one request.
func (c *Client) Title(ctx context.Context, kind MediaType, id int32, language, videoLanguage string) (TitleDetails, error) {
	var appendTo string
	switch kind {
	case MediaMovie:
		appendTo = "credits,release_dates,external_ids,recommendations,similar,videos,translations"
	case MediaSeries:
		appendTo = "credits,aggregate_credits,content_ratings,external_ids,recommendations,similar,videos,translations"
	default:
		return TitleDetails{}, fmt.Errorf("unsupported TMDB title type %q", kind)
	}
	query := url.Values{"language": {language}, "include_video_language": {videoLanguage + ",en"}, "append_to_response": {appendTo}}
	var details TitleDetails
	err := c.get(ctx, "/"+string(kind)+"/"+strconv.FormatInt(int64(id), 10), query, &details)
	return details, err
}
