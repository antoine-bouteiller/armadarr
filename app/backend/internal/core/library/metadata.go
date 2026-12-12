package library

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tmdb"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tvdb"
)

// Metadata supplies TMDB title metadata and lookup. A language is a code of MetadataLanguages.
type Metadata interface {
	Movie(ctx context.Context, tmdbID int, language string) (MovieMetadata, error)
	// Series returns the series without episodes. TVDBID is 0 when TMDB links none.
	Series(ctx context.Context, tmdbID int, language string) (SeriesMetadata, error)
	// Search filters by release or first-air year unless year is 0.
	Search(ctx context.Context, kind MediaKind, query string, year int, language string) ([]SearchResult, error)
	// Find returns the TMDB ids of the titles of kind that TMDB links to an IMDb or TVDB id.
	Find(ctx context.Context, kind MediaKind, source ExternalSource, id string) ([]int, error)
}

// EpisodeSource supplies TVDB's aired-order series and episode records.
type EpisodeSource interface {
	// Series returns the season numbers in TVDB aired order, including seasons with no episodes,
	// and the series' genre slugs.
	Series(ctx context.Context, tvdbID int) (TVDBSeries, error)
	// Episodes returns every episode of the series in TVDB aired order, specials included, with
	// names in language, a code of MetadataLanguages.
	Episodes(ctx context.Context, tvdbID int, language string) ([]EpisodeMetadata, error)
}

// ExternalSource identifies the external ID namespace used for a TMDB lookup.
type ExternalSource int

// The supported external ID namespaces.
const (
	ExternalIMDb ExternalSource = iota + 1
	ExternalTVDB
)

// Metadata errors distinguish unavailable data from unsupported catalog values.
var (
	ErrMetadataNotFound    = errors.New("metadata not found")
	ErrUnsupportedLanguage = errors.New("unsupported original language")
	ErrNoTVDBID            = errors.New("series has no TVDB id")
)

// MetadataError identifies which provider prevented a catalog operation.
type MetadataError struct {
	Provider string
	Err      error
	cause    error
	language string
}

func (e *MetadataError) Error() string { return fmt.Sprintf("%s: %v", e.Provider, e.Err) }
func (e *MetadataError) Unwrap() error { return e.Err }

// Cause returns the provider error without the catalog's classification.
func (e *MetadataError) Cause() error { return cmp.Or(e.cause, e.Err) }

// IssueReason classifies the error for metadata and scan issue reporting.
func (e *MetadataError) IssueReason() tasks.IssueReason {
	switch {
	case errors.Is(e, ErrUnsupportedLanguage):
		return "unsupported_language"
	case errors.Is(e, ErrNoTVDBID):
		return "no_tvdb_id"
	case errors.Is(e, ErrMetadataNotFound):
		return tasks.IssueReason(e.Provider + "_not_found")
	default:
		return "metadata_unavailable"
	}
}

func (e *MetadataError) issueParams() map[string]string {
	switch e.IssueReason() {
	case "unsupported_language":
		return map[string]string{"language": e.language}
	case "no_tvdb_id":
		return nil
	case "metadata_unavailable":
		return map[string]string{"error": e.Cause().Error(), "provider": strings.ToUpper(e.Provider)}
	default:
		return map[string]string{"error": e.Cause().Error()}
	}
}

// TitleMetadata is the common metadata of a TMDB title. Zero numbers are unknown.
type TitleMetadata struct {
	IMDbID           string
	Title            string
	Year             int
	Overview         string
	Overviews        map[string]string
	PosterPath       string
	RuntimeMinutes   int
	OriginalLanguage string
	AlternateTitles  []string
	TranslatedTitles map[string]string // By ISO 639-1 code, only for translations that rename the title.
	TMDBRating       float32           // Out of 10, meaningful only when TMDBVotes is not 0.
	TMDBVotes        int
}

// MovieMetadata contains the TMDB title and its earliest known release dates.
type MovieMetadata struct {
	TitleMetadata
	InCinemasOn       *time.Time
	DigitalReleaseOn  *time.Time
	PhysicalReleaseOn *time.Time
}

// SeriesMetadata contains the TMDB title and a link to the TVDB series, when known.
type SeriesMetadata struct {
	TitleMetadata
	TVDBID int
	Status SeriesStatus
}

// SeriesStatus is a series' production status.
type SeriesStatus string

// The supported series production statuses.
const (
	SeriesUpcoming   SeriesStatus = "upcoming"
	SeriesContinuing SeriesStatus = "continuing"
	SeriesEnded      SeriesStatus = "ended"
)

// SeriesType controls how release names are matched to episodes.
type SeriesType string

// The supported series types.
const (
	SeriesStandard SeriesType = "standard"
	SeriesDaily    SeriesType = "daily"
	SeriesAnime    SeriesType = "anime"
)

// SearchResult is a TMDB result. SearchTitles sets LibraryID if the title is in the catalog.
type SearchResult struct {
	TMDBID     int
	Title      string
	Year       int
	Overview   string
	PosterPath string
	LibraryID  int32
}

// TVDBSeries carries official season numbers and genre slugs used to classify a series.
type TVDBSeries struct {
	Seasons []int
	Genres  []string
}

// EpisodeMetadata describes an episode in the TVDB aired order.
type EpisodeMetadata struct {
	TVDBID         int
	SeasonNumber   int
	Number         int
	AbsoluteNumber int
	Title          string
	Overview       string
	AiredAt        *time.Time
	RuntimeMinutes int
}

type tmdbMetadata struct{ client *tmdb.Client }

// NewTMDBMetadata adapts a TMDB client to the library's title metadata interface.
func NewTMDBMetadata(client *tmdb.Client) Metadata { return tmdbMetadata{client: client} }

func (a tmdbMetadata) Movie(ctx context.Context, tmdbID int, language string) (MovieMetadata, error) {
	provider, err := lookupMetadataLanguage(language)
	if err != nil {
		return MovieMetadata{}, err
	}
	item, err := a.client.Movie(ctx, tmdbID, provider.tmdb)
	if err != nil {
		return MovieMetadata{}, tmdbError(err)
	}
	result := MovieMetadata{TitleMetadata: TitleMetadata{
		IMDbID: item.ExternalIDs.IMDbID, Title: item.Title, Year: yearOf(item.ReleaseDate), Overview: item.Overview,
		Overviews:  translatedOverviews(provider.tmdb, item.Overview, item.Translations),
		PosterPath: item.PosterPath, RuntimeMinutes: item.Runtime, OriginalLanguage: item.OriginalLanguage,
		AlternateTitles: alternateTitles(item.AlternativeTitles.Titles), TranslatedTitles: translatedTitles(item.Translations),
		TMDBRating: item.VoteAverage, TMDBVotes: item.VoteCount,
	}}
	for _, country := range item.ReleaseDates.Results {
		for _, release := range country.Dates {
			date := parseDate(release.Date)
			switch release.Type {
			case 3:
				result.InCinemasOn = earlierOf(result.InCinemasOn, date)
			case 4:
				result.DigitalReleaseOn = earlierOf(result.DigitalReleaseOn, date)
			case 5:
				result.PhysicalReleaseOn = earlierOf(result.PhysicalReleaseOn, date)
			}
		}
	}
	return result, nil
}

func (a tmdbMetadata) Series(ctx context.Context, tmdbID int, language string) (SeriesMetadata, error) {
	provider, err := lookupMetadataLanguage(language)
	if err != nil {
		return SeriesMetadata{}, err
	}
	item, err := a.client.Series(ctx, tmdbID, provider.tmdb)
	if err != nil {
		return SeriesMetadata{}, tmdbError(err)
	}
	status := SeriesUpcoming
	switch item.Status {
	case "Returning Series":
		status = SeriesContinuing
	case "Ended", "Canceled":
		status = SeriesEnded
	}
	var runtime int
	if len(item.EpisodeRunTime) > 0 {
		runtime = item.EpisodeRunTime[0]
	}
	return SeriesMetadata{TVDBID: item.ExternalIDs.TVDBID, Status: status, TitleMetadata: TitleMetadata{
		IMDbID: item.ExternalIDs.IMDbID, Title: item.Name, Year: yearOf(item.FirstAirDate), Overview: item.Overview,
		Overviews:  translatedOverviews(provider.tmdb, item.Overview, item.Translations),
		PosterPath: item.PosterPath, RuntimeMinutes: runtime, OriginalLanguage: item.OriginalLanguage,
		AlternateTitles: alternateTitles(item.AlternativeTitles.Results), TranslatedTitles: translatedTitles(item.Translations),
		TMDBRating: item.VoteAverage, TMDBVotes: item.VoteCount,
	}}, nil
}

var overviewLocales = [...]struct{ code, language, region string }{
	{"en", "en-US", "US"},
	{"fr", "fr-FR", "FR"},
}

func translatedOverviews(requestedLanguage, overview string, translations tmdb.Translations) map[string]string {
	result := make(map[string]string, len(overviewLocales))
	for _, locale := range overviewLocales {
		if requestedLanguage == locale.language && overview != "" {
			result[locale.code] = overview
			continue
		}
		var first string
		for _, entry := range translations.Translations {
			if entry.Language != locale.code || entry.Data.Overview == "" {
				continue
			}
			if entry.Region == locale.region {
				first = entry.Data.Overview
				break
			}
			first = cmp.Or(first, entry.Data.Overview)
		}
		result[locale.code] = first
	}
	return result
}

func alternateTitles(titles []tmdb.AlternativeTitle) []string {
	result := make([]string, 0, len(titles))
	for _, title := range titles {
		result = append(result, title.Title)
	}
	return result
}

// translatedTitles keeps the first renaming translation of each language: TMDB lists one per
// region, such as fr-FR and fr-CA.
func translatedTitles(translations tmdb.Translations) map[string]string {
	result := make(map[string]string, len(translations.Translations))
	for _, translation := range translations.Translations {
		title := cmp.Or(translation.Data.Title, translation.Data.Name)
		if _, seen := result[translation.Language]; title != "" && !seen {
			result[translation.Language] = title
		}
	}
	return result
}

func (a tmdbMetadata) Search(ctx context.Context, kind MediaKind, query string, year int, language string) ([]SearchResult, error) {
	provider, err := lookupMetadataLanguage(language)
	if err != nil {
		return nil, err
	}
	switch kind {
	case MediaMovie:
		items, err := a.client.SearchMovies(ctx, query, year, provider.tmdb)
		if err != nil {
			return nil, tmdbError(err)
		}
		results := make([]SearchResult, 0, len(items))
		for _, item := range items {
			results = append(results, SearchResult{TMDBID: item.ID, Title: item.Title, Year: yearOf(item.ReleaseDate), Overview: item.Overview, PosterPath: item.PosterPath})
		}
		return results, nil
	case MediaSeries:
		items, err := a.client.SearchSeries(ctx, query, year, provider.tmdb)
		if err != nil {
			return nil, tmdbError(err)
		}
		results := make([]SearchResult, 0, len(items))
		for _, item := range items {
			results = append(results, SearchResult{TMDBID: item.ID, Title: item.Name, Year: yearOf(item.FirstAirDate), Overview: item.Overview, PosterPath: item.PosterPath})
		}
		return results, nil
	default:
		return nil, fmt.Errorf("%w: unknown media kind %q", ErrInvalidArgument, kind)
	}
}

func (a tmdbMetadata) Find(ctx context.Context, kind MediaKind, source ExternalSource, id string) ([]int, error) {
	if kind != MediaMovie && kind != MediaSeries {
		return nil, fmt.Errorf("%w: unknown media kind %q", ErrInvalidArgument, kind)
	}
	var provider tmdb.ExternalSource
	switch source {
	case ExternalIMDb:
		provider = tmdb.IMDb
	case ExternalTVDB:
		provider = tmdb.TVDB
	default:
		return nil, fmt.Errorf("%w: unknown external ID source %d", ErrInvalidArgument, source)
	}
	items, err := a.client.Find(ctx, provider, id)
	if err != nil {
		return nil, tmdbError(err)
	}
	var result []int
	if kind == MediaMovie {
		for _, item := range items.Movies {
			result = append(result, item.ID)
		}
	} else {
		for _, item := range items.Series {
			result = append(result, item.ID)
		}
	}
	return result, nil
}

func tmdbError(err error) error { return providerError("tmdb", err) }

type tvdbEpisodeSource struct{ client *tvdb.Client }

// NewTVDBEpisodeSource adapts a TVDB client to the library's episode source interface.
func NewTVDBEpisodeSource(client *tvdb.Client) EpisodeSource {
	return tvdbEpisodeSource{client: client}
}

func (a tvdbEpisodeSource) Series(ctx context.Context, tvdbID int) (TVDBSeries, error) {
	item, err := a.client.Series(ctx, tvdbID)
	if err != nil {
		return TVDBSeries{}, tvdbError(err)
	}
	var result TVDBSeries
	for _, season := range item.Seasons {
		if season.Type.Type == "official" {
			result.Seasons = append(result.Seasons, season.Number)
		}
	}
	for _, genre := range item.Genres {
		result.Genres = append(result.Genres, genre.Slug)
	}
	return result, nil
}

func (a tvdbEpisodeSource) Episodes(ctx context.Context, tvdbID int, language string) ([]EpisodeMetadata, error) {
	provider, err := lookupMetadataLanguage(language)
	if err != nil {
		return nil, err
	}
	items, err := a.client.Episodes(ctx, tvdbID, provider.tvdb)
	if err != nil {
		return nil, tvdbError(err)
	}
	result := make([]EpisodeMetadata, 0, len(items))
	for _, item := range items {
		aired := parseDate(item.Aired)
		if aired != nil {
			aired = new(aired.Add(36 * time.Hour))
		} // Next midnight at UTC−12, in UTC.
		result = append(result, EpisodeMetadata{
			TVDBID: item.ID, SeasonNumber: item.SeasonNumber, Number: item.Number,
			AbsoluteNumber: item.AbsoluteNumber, Title: item.Name, Overview: item.Overview, AiredAt: aired, RuntimeMinutes: item.Runtime,
		})
	}
	return result, nil
}

func tvdbError(err error) error { return providerError("tvdb", err) }

func parseDate(value string) *time.Time {
	if len(value) < len(time.DateOnly) {
		return nil
	}
	date, err := time.Parse(time.DateOnly, value[:len(time.DateOnly)])
	if err != nil {
		return nil
	}
	return &date
}

func yearOf(value string) int {
	if date := parseDate(value); date != nil {
		return date.Year()
	}
	return 0
}

func earlierOf(first, second *time.Time) *time.Time {
	if first == nil || (second != nil && second.Before(*first)) {
		return second
	}
	return first
}

// SearchTitles returns the provider's ranked results annotated with matching catalog IDs.
func (l *Library) SearchTitles(ctx context.Context, kind MediaKind, query string, year int) ([]SearchResult, error) {
	if kind != MediaMovie && kind != MediaSeries {
		return nil, fmt.Errorf("%w: unknown media kind %q", ErrInvalidArgument, kind)
	}
	languages, err := l.Languages(ctx)
	if err != nil {
		return nil, err
	}
	results, err := l.metadata.Search(ctx, kind, query, year, languages.Foreign)
	if err != nil {
		return nil, providerError("tmdb", err)
	}
	if len(results) == 0 {
		return results, nil
	}
	ids := make([]int32, 0, len(results))
	for _, result := range results {
		if id, ok := catalogNumber(result.TMDBID); ok && id > 0 {
			ids = append(ids, id)
		}
	}
	catalogIDs, err := l.store.titleIDs(ctx, kind, ids)
	if err != nil {
		return nil, err
	}
	results = slices.Clone(results)
	for i := range results {
		results[i].LibraryID = catalogIDs[results[i].TMDBID]
	}
	return results, nil
}

func providerError(provider string, err error) error {
	var existing *MetadataError
	if errors.As(err, &existing) {
		return err
	}
	cause := err
	if errors.Is(err, tmdb.ErrNotFound) || errors.Is(err, tvdb.ErrNotFound) {
		err = fmt.Errorf("%w: %w", ErrMetadataNotFound, err)
	}
	return &MetadataError{Provider: provider, Err: err, cause: cause}
}

type preparedMovie struct {
	TMDBID           int32
	MetadataLanguage string
	MovieMetadata
}

type preparedSeries struct {
	TMDBID           int32
	TVDBID           int32
	MetadataLanguage string
	TitleMetadata
	Status     SeriesStatus
	SeriesType SeriesType
	Seasons    []int32
	Episodes   []preparedEpisode
}

type episodePosition struct{ season, number int32 }

type preparedEpisode struct {
	TVDBID         int32
	Position       episodePosition
	AbsoluteNumber *int32
	RuntimeMinutes *int32
	Title          string
	Overview       string
	AiredAt        *time.Time
}

// prepareMovie fetches a movie in its metadata language. knownOriginal is the catalogued effective
// original language on refresh, and empty when the title is new. pinned means the operator set it,
// so TMDB's answer cannot change the metadata language.
func (l *Library) prepareMovie(ctx context.Context, tmdbID int, knownOriginal string, pinned bool) (preparedMovie, error) {
	id, err := tmdbCatalogID(tmdbID)
	if err != nil {
		return preparedMovie{}, err
	}
	data, language, err := fetchInMetadataLanguage(ctx, l, knownOriginal, pinned, func(language string) (MovieMetadata, error) {
		data, err := l.metadata.Movie(ctx, tmdbID, language)
		if err != nil {
			return data, providerError("tmdb", err)
		}
		err = l.validateLanguage(ctx, &data.TitleMetadata)
		return data, err
	}, func(data MovieMetadata) string { return data.OriginalLanguage })
	if err != nil {
		return preparedMovie{}, err
	}
	data.AlternateTitles = withTranslatedTitles(MediaMovie, data.TitleMetadata, language)
	return preparedMovie{TMDBID: id, MetadataLanguage: language.metadata, MovieMetadata: data}, nil
}

type titleLanguages struct {
	Languages
	metadata string
}

// fetchInMetadataLanguage asks in the language the known original language gives, or in the
// foreign language for a new title, and asks again when the answer's original language gives
// another metadata language, unless the known original language is pinned.
func fetchInMetadataLanguage[T any](ctx context.Context, l *Library, knownOriginal string, pinned bool, fetch func(string) (T, error), original func(T) string) (T, titleLanguages, error) {
	languages, err := l.Languages(ctx)
	if err != nil {
		var zero T
		return zero, titleLanguages{}, err
	}
	asked := languages.Foreign
	if knownOriginal != "" {
		asked = languages.MetadataLanguage(knownOriginal)
	}
	data, err := fetch(asked)
	if err != nil {
		return data, titleLanguages{}, err
	}
	if wanted := languages.MetadataLanguage(original(data)); !pinned && wanted != asked {
		asked = wanted
		if data, err = fetch(asked); err != nil {
			return data, titleLanguages{}, err
		}
	}
	return data, titleLanguages{Languages: languages, metadata: asked}, nil
}

// withTranslatedTitles adds the native and foreign titles, so a release named in either matches.
func withTranslatedTitles(kind MediaKind, title TitleMetadata, languages titleLanguages) []string {
	titles := slices.Clone(title.AlternateTitles)
	stored := cleanTitle(kind, title.Title)
	for _, code := range []string{languages.Native, languages.Foreign} {
		if translated := title.TranslatedTitles[code]; translated != "" && cleanTitle(kind, translated) != stored {
			titles = append(titles, translated)
		}
	}
	return titles
}

// prepareSeries fetches a series in its metadata language. tvdbOverride is the folder's TVDB
// token on insert, or the catalogued ID on refresh. knownOriginal and pinned are as for prepareMovie.
func (l *Library) prepareSeries(ctx context.Context, tmdbID, tvdbOverride int, knownOriginal string, pinned bool) (preparedSeries, error) {
	id, err := tmdbCatalogID(tmdbID)
	if err != nil {
		return preparedSeries{}, err
	}
	data, language, err := fetchInMetadataLanguage(ctx, l, knownOriginal, pinned, func(language string) (SeriesMetadata, error) {
		data, err := l.metadata.Series(ctx, tmdbID, language)
		if err != nil {
			return data, providerError("tmdb", err)
		}
		err = l.validateLanguage(ctx, &data.TitleMetadata)
		return data, err
	}, func(data SeriesMetadata) string { return data.OriginalLanguage })
	if err != nil {
		return preparedSeries{}, err
	}
	data.AlternateTitles = withTranslatedTitles(MediaSeries, data.TitleMetadata, language)
	if tvdbOverride != 0 {
		data.TVDBID = tvdbOverride
	}
	if data.TVDBID == 0 {
		return preparedSeries{}, providerError("tvdb", ErrNoTVDBID)
	}
	tvdbID, ok := catalogNumber(data.TVDBID)
	if !ok {
		return preparedSeries{}, providerError("tvdb", fmt.Errorf("invalid series id %d", data.TVDBID))
	}
	details, err := l.episodes.Series(ctx, data.TVDBID)
	if err != nil {
		return preparedSeries{}, providerError("tvdb", err)
	}
	episodes, err := l.episodes.Episodes(ctx, data.TVDBID, language.metadata)
	if err != nil {
		return preparedSeries{}, providerError("tvdb", err)
	}
	prepared := preparedSeries{
		TMDBID: id, TVDBID: tvdbID, MetadataLanguage: language.metadata, TitleMetadata: data.TitleMetadata,
		Status: data.Status, SeriesType: detectSeriesType(details),
	}
	seasons := make(map[int32]bool, len(details.Seasons))
	for _, number := range details.Seasons {
		season, ok := catalogNumber(number)
		if !ok {
			return preparedSeries{}, providerError("tvdb", fmt.Errorf("invalid season number %d", number))
		}
		seasons[season] = true
	}
	positions := make(map[episodePosition]bool, len(episodes))
	ids := make(map[int32]bool, len(episodes))
	for _, episode := range episodes {
		entry, err := prepareEpisode(episode)
		if err != nil {
			return preparedSeries{}, providerError("tvdb", err)
		}
		if positions[entry.Position] || ids[entry.TVDBID] {
			return preparedSeries{}, providerError("tvdb", fmt.Errorf("duplicate episode id or position for episode %d", episode.TVDBID))
		}
		positions[entry.Position], ids[entry.TVDBID] = true, true
		seasons[entry.Position.season] = true
		prepared.Episodes = append(prepared.Episodes, entry)
	}
	for season := range seasons {
		prepared.Seasons = append(prepared.Seasons, season)
	}
	slices.Sort(prepared.Seasons)
	return prepared, nil
}

func (l *Library) validateLanguage(ctx context.Context, title *TitleMetadata) error {
	if title.OriginalLanguage == "cn" {
		title.OriginalLanguage = "zh"
	}
	supported, err := l.store.supportedLanguage(ctx, title.OriginalLanguage)
	if err != nil {
		return err
	}
	if !supported {
		return &MetadataError{Provider: "tmdb", Err: fmt.Errorf("%w %q", ErrUnsupportedLanguage, title.OriginalLanguage), language: title.OriginalLanguage}
	}
	return nil
}

func detectSeriesType(series TVDBSeries) SeriesType {
	if slices.Contains(series.Genres, "anime") {
		return SeriesAnime
	}
	regular := false
	for _, season := range series.Seasons {
		if season == 0 {
			continue
		}
		if season < 1900 {
			return SeriesStandard
		}
		regular = true
	}
	if regular {
		return SeriesDaily
	}
	return SeriesStandard
}

func prepareEpisode(episode EpisodeMetadata) (preparedEpisode, error) {
	id, idOK := catalogNumber(episode.TVDBID)
	season, seasonOK := catalogNumber(episode.SeasonNumber)
	number, numberOK := catalogNumber(episode.Number)
	if !idOK || id == 0 || !seasonOK || !numberOK {
		return preparedEpisode{}, fmt.Errorf("invalid episode identity %d at S%02dE%02d", episode.TVDBID, episode.SeasonNumber, episode.Number)
	}
	return preparedEpisode{
		TVDBID: id, Position: episodePosition{season, number}, AbsoluteNumber: optionalNumber(episode.AbsoluteNumber),
		RuntimeMinutes: optionalNumber(episode.RuntimeMinutes), Title: episode.Title, Overview: episode.Overview, AiredAt: episode.AiredAt,
	}, nil
}

func tmdbCatalogID(id int) (int32, error) {
	number, ok := catalogNumber(id)
	if !ok || number == 0 {
		return 0, fmt.Errorf("%w: invalid TMDB id %d", ErrInvalidArgument, id)
	}
	return number, nil
}

func catalogNumber(value int) (int32, bool) {
	if value < 0 || value > math.MaxInt32 {
		return 0, false
	}
	return int32(value), true
}

func optionalNumber(value int) *int32 {
	if number, ok := catalogNumber(value); ok && number > 0 {
		return &number
	}
	return nil
}

// tmdbRating returns NULLs for a title without votes, whose average TMDB reports as 0.
func tmdbRating(title TitleMetadata) (*float32, *int32) {
	votes := optionalNumber(title.TMDBVotes)
	if votes == nil {
		return nil, nil
	}
	return &title.TMDBRating, votes
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func cleanTitle(kind MediaKind, title string) string {
	return parser.CleanTitle(parser.MediaKind(kind), title)
}
