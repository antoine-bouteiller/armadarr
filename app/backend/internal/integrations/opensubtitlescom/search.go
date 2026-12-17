package opensubtitlescom

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
)

// Query identifies a movie or a specific episode and an optional movie hash.
type Query struct {
	IMDbID    string
	TMDBID    int32
	Year      int
	IsEpisode bool
	Season    int
	Episode   int
	Language  string
	MovieHash string
}

// Match is a single-file subtitle with verified feature identity.
type Match struct {
	FileID          int64
	Language        string
	Forced          bool
	HearingImpaired bool
	Release         string
	HashMatch       bool
}

type feature struct {
	IMDbID       int64 `json:"imdb_id"`
	TMDBID       int64 `json:"tmdb_id"`
	ParentIMDbID int64 `json:"parent_imdb_id"`
	ParentTMDBID int64 `json:"parent_tmdb_id"`
	Year         int   `json:"year"`
	Season       *int  `json:"season_number"`
	Episode      *int  `json:"episode_number"`
}

type subtitle struct {
	Attributes struct {
		Language        string  `json:"language"`
		Forced          bool    `json:"foreign_parts_only"`
		HearingImpaired bool    `json:"hearing_impaired"`
		Release         string  `json:"release"`
		HashMatch       bool    `json:"moviehash_match"`
		Discs           int     `json:"nb_cd"`
		Feature         feature `json:"feature_details"`
		Files           []struct {
			ID   int64 `json:"file_id"`
			Disc int   `json:"cd_number"`
		} `json:"files"`
	} `json:"attributes"`
}

// Searchable reports whether the language and feature identity qualify for a search.
func (q Query) Searchable() bool {
	_, _, _, ok := q.searchIdentity()
	return ok
}

func (q Query) searchIdentity() (language string, imdb, tmdb int64, ok bool) {
	language = normalizeLanguage(q.Language)
	imdb, tmdb = numericIMDbID(q.IMDbID), int64(q.TMDBID)
	ok = language != "" && (!q.IsEpisode || (q.Season >= 0 && q.Episode > 0)) &&
		(imdb > 0 || (tmdb > 0 && (q.IsEpisode || q.Year > 0)))
	return language, imdb, tmdb, ok
}

// Search uses the app key alone and discards rows that do not prove their feature identity.
func (c *Client) Search(ctx context.Context, query Query) ([]Match, error) {
	language, imdb, tmdb, ok := query.searchIdentity()
	if !ok {
		return nil, nil
	}
	params := url.Values{"languages": {language}}
	prefix := ""
	if query.IsEpisode {
		prefix = "parent_"
		params.Set("season_number", strconv.Itoa(query.Season))
		params.Set("episode_number", strconv.Itoa(query.Episode))
	}
	if imdb != 0 {
		params.Set(prefix+"imdb_id", strconv.FormatInt(imdb, 10))
	} else {
		params.Set(prefix+"tmdb_id", strconv.FormatInt(tmdb, 10))
	}
	if query.MovieHash != "" {
		params.Set("moviehash", strings.ToLower(query.MovieHash))
	}

	var reply struct {
		Data []subtitle `json:"data"`
	}
	if _, err := c.api(ctx, "subtitles?"+params.Encode(), nil, "", &reply); err != nil {
		return nil, err
	}
	if reply.Data == nil {
		return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	var matches []Match
	for _, row := range reply.Data {
		attrs := row.Attributes
		if len(attrs.Files) != 1 || attrs.Discs > 1 || attrs.Files[0].Disc > 1 || attrs.Files[0].ID <= 0 ||
			normalizeLanguage(attrs.Language) != language || !query.matches(attrs.Feature, imdb, tmdb) {
			continue
		}
		matches = append(matches, Match{
			FileID: attrs.Files[0].ID, Language: language, Forced: attrs.Forced, HearingImpaired: attrs.HearingImpaired,
			Release: attrs.Release, HashMatch: query.MovieHash != "" && attrs.HashMatch,
		})
	}
	return matches, nil
}

func (q Query) matches(got feature, imdb, tmdb int64) bool {
	if q.IsEpisode {
		return got.Season != nil && got.Episode != nil && *got.Season == q.Season && *got.Episode == q.Episode &&
			((imdb > 0 && got.ParentIMDbID == imdb) || (imdb == 0 && got.ParentTMDBID == tmdb))
	}
	if imdb > 0 {
		return got.IMDbID == imdb
	}
	return got.TMDBID == tmdb && got.Year == q.Year
}

func numericIMDbID(raw string) int64 {
	digits := strings.TrimPrefix(strings.ToLower(raw), "tt")
	if digits == "" || strings.IndexFunc(digits, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return 0
	}
	id, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0
	}
	return id
}

func normalizeLanguage(raw string) string {
	// Only the English search mapping has been qualified.
	if strings.EqualFold(strings.TrimSpace(raw), "en") {
		return "en"
	}
	return ""
}
