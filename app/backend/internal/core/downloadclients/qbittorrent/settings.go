package qbittorrent

import "encoding/json"

// Default categories apply to clients configured before per-kind routing.
const (
	DefaultMovieCategory  = "movies"
	DefaultSeriesCategory = "tv"
)

// Settings is the plain, stored configuration of one qBittorrent client.
type Settings struct {
	URL            string `json:"url"` // WebUI base URL
	Username       string `json:"username,omitempty"`
	MovieCategory  string `json:"movie_category"`
	SeriesCategory string `json:"series_category"`
}

// UnmarshalJSON defaults legacy configurations without categories. Explicit empty values
// are preserved so the client can receive uncategorized grabs.
func (s *Settings) UnmarshalJSON(data []byte) error {
	type plain Settings
	parsed := plain{MovieCategory: DefaultMovieCategory, SeriesCategory: DefaultSeriesCategory}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return err
	}
	*s = Settings(parsed)
	return nil
}

// Secrets is the sealed configuration of one qBittorrent client.
type Secrets struct {
	Password string `json:"password"`
}
