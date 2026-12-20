package requests

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/requests/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tmdb"
)

// Title is the public title view, without storage IDs, file paths or settings.
type Title struct {
	Poster
	BackdropPath     string
	Certification    string
	RuntimeMinutes   int32
	Genres           []string
	OriginalLanguage string
	Rating           float32
	Votes            int32
	Tagline          string
	Overview         string
	Crew             []CrewMember
	Seasons          []Season
	Details          Details
	Cast             []CastMember
	Recommendations  []Poster
	Similar          []Poster
	PlexURL          string
}

// CrewMember is one credited person together with their relevant jobs.
type CrewMember struct {
	Name string
	Jobs []string
}

// CastMember is one credited performer and their role or roles.
type CastMember struct {
	Name        string
	Character   string
	ProfilePath string
}

// Season carries the aired-order episode summary and request state.
type Season struct {
	library.SeasonSummary
	AirDate   string
	Requested bool
}

// ReleaseDate is a public release date with TMDB's type (3, 4 or 5).
type ReleaseDate struct {
	Type int
	Date string
}

// Details holds the optional facts and links displayed in the details panel.
type Details struct {
	Status              string
	ReleaseDates        []ReleaseDate
	FirstAirDate        string
	NextAirDate         string
	LastAirDate         string
	Budget              int64
	Revenue             int64
	ProductionCountries []string
	Companies           []string
	IMDbID              string
	TVDBID              int32
	TrailerKey          string
}

type interfaceLocale struct{ code, language, region string }

func localeFor(code string) (interfaceLocale, error) {
	switch code {
	case "", "en":
		return interfaceLocale{"en", "en-US", "US"}, nil
	case "fr":
		return interfaceLocale{"fr", "fr-FR", "FR"}, nil
	default:
		return interfaceLocale{}, fmt.Errorf("%w: unsupported interface locale %q", library.ErrInvalidArgument, code)
	}
}

// GetTitle reads localized provider data, preserving catalog metadata and season selection.
func (r *Requests) GetTitle(ctx context.Context, key TitleKey, localeCode string) (Title, error) {
	if err := key.validate(); err != nil {
		return Title{}, err
	}
	locale, err := localeFor(localeCode)
	if err != nil {
		return Title{}, err
	}
	catalogued, err := r.catalogTitle(ctx, key)
	if err != nil {
		return Title{}, err
	}
	waiting, err := r.queries.PendingTitles(ctx, sqlc.PendingTitlesParams{Kind: sqlc.MediaKind(key.Kind), TmdbIds: []int32{key.TMDBID}})
	if err != nil {
		return Title{}, err
	}
	page := Title{Poster: Poster{Key: key, Requested: len(waiting) != 0}}
	details, err := r.tmdb.Title(ctx, providerKind(key.Kind), key.TMDBID, locale.language, locale.code)
	if err != nil {
		if ctx.Err() != nil {
			return Title{}, ctx.Err()
		}
		if catalogued.ID == 0 {
			return Title{}, tmdbError(err, true)
		}
	} else {
		page = mapTitle(page.Poster, details, locale)
	}
	if catalogued.ID != 0 {
		applyCatalogMetadata(&page, catalogued, locale, err != nil)
		if r.plexURL != nil {
			if page.PlexURL, err = r.plexURL(ctx, key.Kind, catalogued.ID); err != nil {
				return Title{}, err
			}
		}
	} else {
		languages, err := r.catalog.Languages(ctx)
		if err != nil {
			return Title{}, err
		}
		page.Name, err = translatedName(details, page.Name, languages.MetadataLanguage(details.OriginalLanguage), locale.language)
		if err != nil {
			return Title{}, err
		}
	}
	if key.Kind == library.MediaSeries {
		var summaries []library.SeasonSummary
		if catalogued.ID != 0 {
			summaries, err = r.catalog.CatalogSeasonSummaries(ctx, catalogued.ID)
		} else {
			summaries, err = r.providerSeasons(ctx, int(page.Details.TVDBID), locale.code)
		}
		if err != nil {
			return Title{}, err
		}
		pending, err := r.pendingSeasons(ctx, key)
		if err != nil {
			return Title{}, err
		}
		for _, season := range summaries {
			item := Season{SeasonSummary: season, Requested: slices.Contains(pending, season.Number)}
			if season.NextAirDate != nil {
				// The catalog stores the instant an air date has elapsed worldwide.
				item.AirDate = season.NextAirDate.UTC().Add(-36 * time.Hour).Format(time.DateOnly)
			}
			page.Seasons = append(page.Seasons, item)
		}
	}
	return page, r.markBadges(ctx, page.Recommendations, page.Similar)
}

func mapTitle(poster Poster, details tmdb.TitleDetails, locale interfaceLocale) Title {
	details.Type = providerKind(poster.Key.Kind)
	poster.Name, poster.Year, poster.ImagePath = resultFields(details.Result)
	page := Title{
		Poster: poster, BackdropPath: details.BackdropPath, RuntimeMinutes: details.Runtime, Genres: names(details.Genres),
		OriginalLanguage: details.OriginalLanguage, Tagline: details.Tagline, Overview: details.Overview,
		Crew:            keyCrew(details.CreatedBy, details.Credits.Crew),
		Recommendations: posters(details.Recommendations.Results, poster.Key.Kind), Similar: posters(details.Similar.Results, poster.Key.Kind),
		Details: Details{
			Status: details.Status, Budget: details.Budget, Revenue: details.Revenue,
			IMDbID: cmp.Or(details.ExternalIDs.IMDbID, details.IMDbID), TVDBID: providerID(details.ExternalIDs.TVDBID),
			TrailerKey: trailer(details.Videos.Results, locale.code),
		},
	}
	if details.VoteCount > 0 {
		page.Rating, page.Votes = details.VoteAverage, details.VoteCount
	}
	for _, country := range details.ProductionCountries {
		if country.Code != "" {
			page.Details.ProductionCountries = append(page.Details.ProductionCountries, country.Code)
		}
	}
	if poster.Key.Kind == library.MediaMovie {
		page.Certification, page.Details.ReleaseDates = movieReleases(details.ReleaseDates, locale.region)
		page.Details.Companies = names(details.Companies)
		page.Cast = cast(details.Credits.Cast)
	} else {
		if len(details.EpisodeRunTime) != 0 {
			page.RuntimeMinutes = details.EpisodeRunTime[0]
		}
		page.Certification = seriesRating(details, locale.region)
		page.Details.FirstAirDate, page.Details.NextAirDate, page.Details.LastAirDate = dateOnly(details.FirstAirDate), dateOnly(details.NextEpisode.AirDate), dateOnly(details.LastAirDate)
		page.Details.Companies = names(details.Networks)
		page.Cast = cast(details.AggregateCredits.Cast)
	}
	return page
}

func applyCatalogMetadata(page *Title, catalogued library.CatalogTitle, locale interfaceLocale, fallback bool) {
	page.InLibrary, page.Availability = true, catalogued.Availability
	page.Name, page.OriginalLanguage = catalogued.Title.Title, catalogued.OriginalLanguage
	page.RuntimeMinutes = valueOf(catalogued.RuntimeMinutes)
	page.Rating, page.Votes = valueOf(catalogued.TMDBRating), valueOf(catalogued.TMDBVotes)
	page.Year = cmp.Or(page.Year, valueOf(catalogued.Year))
	page.ImagePath = cmp.Or(page.ImagePath, valueOf(catalogued.PosterPath))
	page.Details.IMDbID = cmp.Or(page.Details.IMDbID, valueOf(catalogued.IMDbID))
	page.Details.TVDBID = cmp.Or(page.Details.TVDBID, catalogued.TVDBID)
	page.Overview = cmp.Or(catalogued.Overviews[locale.code], page.Overview, catalogued.Overview)
	if fallback {
		switch catalogued.SeriesStatus {
		case library.SeriesUpcoming:
			page.Details.Status = "Upcoming"
		case library.SeriesContinuing:
			page.Details.Status = "Returning Series"
		case library.SeriesEnded:
			page.Details.Status = "Ended"
		}
	}
}

func translatedName(details tmdb.TitleDetails, localized, language, requested string) (string, error) {
	provider, err := library.TMDBLanguage(language)
	if err != nil || provider == requested {
		return localized, err
	}
	code, region, _ := strings.Cut(provider, "-")
	var first string
	for _, entry := range details.Translations.Translations {
		name := cmp.Or(entry.Data.Title, entry.Data.Name)
		if entry.Language != code || name == "" {
			continue
		}
		if entry.Region == region {
			return name, nil
		}
		first = cmp.Or(first, name)
	}
	return cmp.Or(first, details.OriginalTitle, details.OriginalName, localized), nil
}

func (r *Requests) catalogTitle(ctx context.Context, key TitleKey) (library.CatalogTitle, error) {
	titles, err := r.catalog.CatalogTitles(ctx, key.Kind, []int32{key.TMDBID})
	return titles[key.TMDBID], err
}

func (r *Requests) pendingSeasons(ctx context.Context, key TitleKey) ([]int32, error) {
	return r.queries.PendingSeasons(ctx, sqlc.PendingSeasonsParams{Kind: sqlc.MediaKind(key.Kind), TmdbID: key.TMDBID})
}

func (r *Requests) providerSeasons(ctx context.Context, tvdbID int, language string) ([]library.SeasonSummary, error) {
	if tvdbID <= 0 {
		return nil, nil
	}
	show, err := r.episodes.Series(ctx, tvdbID)
	if err != nil {
		return nil, &library.MetadataError{Provider: "tvdb", Err: err}
	}
	episodes, err := r.episodes.Episodes(ctx, tvdbID, language)
	if err != nil {
		return nil, &library.MetadataError{Provider: "tvdb", Err: err}
	}
	now := time.Now()
	seasons := make(map[int32]library.SeasonSummary)
	for _, number := range show.Seasons {
		if number >= 0 && number <= math.MaxInt32 {
			seasons[int32(number)] = library.SeasonSummary{Number: int32(number)}
		}
	}
	for _, episode := range episodes {
		if episode.SeasonNumber < 0 || episode.SeasonNumber > math.MaxInt32 {
			continue
		}
		number := int32(episode.SeasonNumber)
		season := seasons[number]
		season.Number = number
		season.EpisodeCount++
		if date := episode.AiredAt; date != nil && date.After(now) && (season.NextAirDate == nil || date.Before(*season.NextAirDate)) {
			season.NextAirDate = date
		}
		seasons[number] = season
	}
	result := make([]library.SeasonSummary, 0, len(seasons))
	for _, season := range seasons {
		result = append(result, season)
	}
	slices.SortFunc(result, func(first, second library.SeasonSummary) int { return cmp.Compare(first.Number, second.Number) })
	return result, nil
}

func providerID(id int) int32 {
	if id <= 0 || id > math.MaxInt32 {
		return 0
	}
	return int32(id)
}
