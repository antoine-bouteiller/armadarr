package requests

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/requests/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tmdb"
)

// Poster is a title and its catalog or pending request badge.
type Poster struct {
	Key          TitleKey
	Name         string
	Year         int32
	ImagePath    string
	Availability library.Availability
	InLibrary    bool
	Requested    bool
}

// DiscoverRow is one of the first-page provider lists in its original order.
type DiscoverRow struct {
	List   tmdb.List
	Titles []Poster
}

// ListDiscover reads and annotates the four Discover rows.
func (r *Requests) ListDiscover(ctx context.Context) ([]DiscoverRow, error) {
	_, language, err := r.foreignLanguage(ctx)
	if err != nil {
		return nil, err
	}
	lists := [...]struct {
		list tmdb.List
		kind library.MediaKind
	}{{tmdb.Trending, ""}, {tmdb.PopularMovies, library.MediaMovie}, {tmdb.PopularSeries, library.MediaSeries}, {tmdb.UpcomingMovies, library.MediaMovie}}
	rows := make([]DiscoverRow, 0, len(lists))
	groups := make([][]Poster, 0, len(lists))
	for _, list := range lists {
		results, err := r.tmdb.List(ctx, list.list, language)
		if err != nil {
			return nil, tmdbError(err, false)
		}
		titles := posters(results, list.kind)
		rows = append(rows, DiscoverRow{List: list.list, Titles: titles})
		groups = append(groups, titles)
	}
	return rows, r.markBadges(ctx, groups...)
}

func posters(results []tmdb.Result, fallback library.MediaKind) []Poster {
	var titles []Poster
	for _, result := range results {
		if result.Type == "" {
			result.Type = providerKind(fallback)
		}
		if kind := catalogKind(result.Type); kind != "" && result.ID > 0 {
			name, year, image := resultFields(result)
			titles = append(titles, Poster{Key: TitleKey{Kind: kind, TMDBID: result.ID}, Name: name, Year: year, ImagePath: image})
		}
	}
	return titles
}

func (r *Requests) markBadges(ctx context.Context, groups ...[]Poster) error {
	ids := make(map[library.MediaKind][]int32)
	for _, group := range groups {
		for _, title := range group {
			ids[title.Key.Kind] = append(ids[title.Key.Kind], title.Key.TMDBID)
		}
	}
	catalogues := make(map[library.MediaKind]map[int32]library.CatalogTitle, len(ids))
	pending := make(map[TitleKey]bool)
	for kind, tmdbIDs := range ids {
		catalogued, err := r.catalog.CatalogTitles(ctx, kind, tmdbIDs)
		if err != nil {
			return err
		}
		catalogues[kind] = catalogued
		waiting, err := r.queries.PendingTitles(ctx, sqlc.PendingTitlesParams{Kind: sqlc.MediaKind(kind), TmdbIds: tmdbIDs})
		if err != nil {
			return err
		}
		for _, id := range waiting {
			pending[TitleKey{Kind: kind, TMDBID: id}] = true
		}
	}
	for _, group := range groups {
		for index, title := range group {
			stored, found := catalogues[title.Key.Kind][title.Key.TMDBID]
			group[index].InLibrary, group[index].Availability, group[index].Requested = found, stored.Availability, pending[title.Key]
		}
	}
	return nil
}

// SearchRow is a movie, series, or person from a ranked search.
type SearchRow struct {
	Type      tmdb.MediaType
	TMDBID    int32
	Name      string
	Year      int32
	ImagePath string
	InLibrary bool
}

// SearchGlobal reads only the first provider page and ranks catalog titles first.
func (r *Requests) SearchGlobal(ctx context.Context, query string) ([]SearchRow, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	_, language, err := r.foreignLanguage(ctx)
	if err != nil {
		return nil, err
	}
	results, err := r.tmdb.SearchMulti(ctx, query, language)
	if err != nil {
		return nil, tmdbError(err, false)
	}
	return r.rankSearch(ctx, results)
}

// ListPersonTitles reads credits once, deduplicating non-adult titles before ranking.
func (r *Requests) ListPersonTitles(ctx context.Context, id int32) (string, []SearchRow, error) {
	if id <= 0 {
		return "", nil, tmdbError(tmdb.ErrNotFound, true)
	}
	_, language, err := r.foreignLanguage(ctx)
	if err != nil {
		return "", nil, err
	}
	person, err := r.tmdb.Person(ctx, id, language)
	if err != nil {
		return "", nil, tmdbError(err, true)
	}
	var titles []tmdb.Result
	seen := make(map[TitleKey]bool)
	for _, credits := range [][]tmdb.Result{person.CombinedCredits.Cast, person.CombinedCredits.Crew} {
		for _, credit := range credits {
			key := TitleKey{Kind: catalogKind(credit.Type), TMDBID: credit.ID}
			if key.Kind != "" && key.TMDBID > 0 && !credit.Adult && !seen[key] {
				seen[key] = true
				titles = append(titles, credit)
			}
		}
	}
	slices.SortStableFunc(titles, func(first, second tmdb.Result) int { return cmp.Compare(second.Popularity, first.Popularity) })
	rows, err := r.rankSearch(ctx, titles)
	return person.Name, rows, err
}

func (r *Requests) rankSearch(ctx context.Context, results []tmdb.Result) ([]SearchRow, error) {
	ids := make(map[library.MediaKind][]int32)
	for _, result := range results {
		if kind := catalogKind(result.Type); kind != "" && result.ID > 0 {
			ids[kind] = append(ids[kind], result.ID)
		}
	}
	matches := make(map[library.MediaKind]map[int]int32, len(ids))
	for kind, tmdbIDs := range ids {
		catalogued, err := r.catalog.CatalogTitleIDs(ctx, kind, tmdbIDs)
		if err != nil {
			return nil, err
		}
		matches[kind] = catalogued
	}
	var tracked, more []SearchRow
	for _, result := range results {
		kind := catalogKind(result.Type)
		if (kind == "" && result.Type != tmdb.MediaPerson) || result.ID <= 0 {
			continue
		}
		name, year, image := resultFields(result)
		row := SearchRow{Type: result.Type, TMDBID: result.ID, Name: name, Year: year, ImagePath: image, InLibrary: matches[kind][int(result.ID)] != 0}
		if row.InLibrary {
			tracked = append(tracked, row)
		} else {
			more = append(more, row)
		}
	}
	return append(tracked, more...), nil
}

func (r *Requests) foreignLanguage(ctx context.Context) (library.Languages, string, error) {
	languages, err := r.catalog.Languages(ctx)
	if err != nil {
		return library.Languages{}, "", err
	}
	language, err := library.TMDBLanguage(languages.Foreign)
	return languages, language, err
}

func catalogKind(kind tmdb.MediaType) library.MediaKind {
	switch kind {
	case tmdb.MediaMovie:
		return library.MediaMovie
	case tmdb.MediaSeries:
		return library.MediaSeries
	default:
		return ""
	}
}

func providerKind(kind library.MediaKind) tmdb.MediaType {
	switch kind {
	case library.MediaMovie:
		return tmdb.MediaMovie
	case library.MediaSeries:
		return tmdb.MediaSeries
	default:
		return ""
	}
}

func resultFields(result tmdb.Result) (name string, year int32, image string) {
	switch result.Type {
	case tmdb.MediaMovie:
		return result.Title, yearOf(result.ReleaseDate), result.PosterPath
	case tmdb.MediaSeries:
		return result.Name, yearOf(result.FirstAirDate), result.PosterPath
	default:
		return result.Name, 0, result.ProfilePath
	}
}

func yearOf(value string) int32 {
	date, err := time.Parse(time.DateOnly, dateOnly(value))
	if err != nil {
		return 0
	}
	year := date.Year()
	if year >= 0 && year <= 9999 {
		return int32(year)
	}
	return 0
}

func dateOnly(value string) string {
	if len(value) < len(time.DateOnly) {
		return ""
	}
	return value[:len(time.DateOnly)]
}

func catalogPoster(key TitleKey, title library.CatalogTitle) Poster {
	return Poster{Key: key, Name: title.Title.Title, Year: valueOf(title.Year), ImagePath: valueOf(title.PosterPath), InLibrary: true, Availability: title.Availability}
}

func valueOf[T any](value *T) T {
	if value != nil {
		return *value
	}
	var zero T
	return zero
}
