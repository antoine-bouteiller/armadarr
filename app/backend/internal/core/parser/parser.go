package parser

import (
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/movie"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/series"
)

// MediaKind is "movie" or "series".
type MediaKind string

// The media kinds.
const (
	MediaMovie  MediaKind = "movie"
	MediaSeries MediaKind = "series"
)

// Quality is the quality a name declares, in the numbering of its media kind's app: Radarr's for
// movies and Sonarr's for series.
type Quality struct {
	Name       string // from Qualities, such as "WEBDL-1080p", or "Unknown"
	Source     int
	Resolution int // 0, 480, 576, 720, 1080 or 2160
	Modifier   int // movies only
	Version    int // 1, or 2 and above for a proper or repack
	Real       int
}

// Movie is a parsed movie name.
type Movie struct {
	Titles         []string
	Year           int // 0 when absent
	Edition        string
	Quality        Quality
	ReleaseGroup   string
	Languages      []int    // legacy Radarr language IDs
	AudioLanguages []int    // the same numbering, excluding subtitle tags
	MultiAudio     bool     // standalone MULTi tag, not multi-language subtitles
	TimedOut       []string // patterns whose match timed out, then "budget" once the parse budget is spent
}

// Episode is a parsed episode name.
type Episode struct {
	SeriesTitle     string
	Seasons         []int // every season the name lists, in order
	Episodes        []int
	Absolutes       []int
	AirDate         string // "2026-01-05", or ""
	FullSeason      bool
	IsPartialSeason bool
	IsSeasonExtra   bool
	Special         bool
	ReleaseType     int // Sonarr enumeration used by custom formats
	Quality         Quality
	ReleaseGroup    string
	Languages       []int    // legacy Sonarr language IDs
	AudioLanguages  []int    // the same numbering, excluding subtitle tags
	MultiAudio      bool     // standalone MULTi tag, not multi-language subtitles
	TimedOut        []string // patterns whose match timed out, then "budget" once the parse budget is spent
}

// ParseMovie parses a movie release or file name as Radarr does. ok is false when Radarr finds no
// movie in it. TimedOut is set either way.
func ParseMovie(name string) (Movie, bool) {
	session := rx.NewSession()
	info, ok := movie.Parse(session, name)
	if !ok {
		return Movie{TimedOut: session.TimedOut}, false
	}
	queue := info.Quality
	return Movie{
		Titles:  info.Titles,
		Year:    info.Year,
		Edition: info.Edition,
		Quality: Quality{
			Name:       queue.Quality.Name,
			Source:     queue.Quality.Source,
			Resolution: queue.Quality.Resolution,
			Modifier:   queue.Quality.Modifier,
			Version:    queue.Revision.Version,
			Real:       queue.Revision.Real,
		},
		ReleaseGroup:   info.ReleaseGroup,
		Languages:      info.Languages,
		AudioLanguages: info.AudioLanguages,
		MultiAudio:     info.MultiAudio,
		TimedOut:       session.TimedOut,
	}, true
}

// ParseEpisode parses an episode release or file name as Sonarr does. ok is false when Sonarr finds
// no episode in it. TimedOut is set either way.
func ParseEpisode(name string) (Episode, bool) {
	s := rx.NewSession()
	info, ok := series.ParseTitle(s, name)
	return episode(s, info, ok)
}

// ParseEpisodePath parses an episode file path as Sonarr does: from the file name, then with its
// season folder or parent folder.
func ParseEpisodePath(path string) (Episode, bool) {
	s := rx.NewSession()
	info, ok := series.ParsePath(s, path)
	return episode(s, info, ok)
}

// ParseEpisodeQuality parses only the quality a series release name declares, as Sonarr does,
// except that Resolution is 0 unless the name states it.
func ParseEpisodeQuality(name string) Quality {
	model := series.ParseQuality(rx.NewSession(), name)
	quality := episodeQuality(model)
	if !model.ResolutionStated() {
		quality.Resolution = 0
	}
	return quality
}

func episodeQuality(queue series.QualityModel) Quality {
	return Quality{
		Name:       queue.Quality.Name,
		Source:     queue.Quality.Source,
		Resolution: queue.Quality.Resolution,
		Version:    queue.Revision.Version,
		Real:       queue.Revision.Real,
	}
}

func episode(session *rx.Session, info series.Info, ok bool) (Episode, bool) {
	if !ok {
		return Episode{TimedOut: session.TimedOut}, false
	}
	return Episode{
		SeriesTitle:     info.SeriesTitle,
		Seasons:         info.SeasonNumbers,
		Episodes:        info.EpisodeNumbers,
		Absolutes:       info.AbsoluteEpisodeNumbers,
		AirDate:         info.AirDate,
		FullSeason:      info.FullSeason,
		IsPartialSeason: info.IsPartialSeason,
		IsSeasonExtra:   info.IsSeasonExtra,
		Special:         info.Special,
		ReleaseType:     info.ReleaseType(),
		Quality:         episodeQuality(info.Quality),
		ReleaseGroup:    info.ReleaseGroup,
		Languages:       info.Languages,
		AudioLanguages:  info.AudioLanguages,
		MultiAudio:      info.MultiAudio,
		TimedOut:        session.TimedOut,
	}, true
}

// LanguageOriginal is the release language ID for the catalog title's original audio.
const LanguageOriginal = -2

// LanguageCode maps a Radarr or Sonarr language ID to an ISO 639-1 base code.
// Special values (including Original) and unknown IDs have no code.
func LanguageCode(kind MediaKind, id int) string {
	switch kind {
	case MediaMovie:
		return movie.LanguageCode(id)
	case MediaSeries:
		return series.LanguageCode(id)
	default:
		return ""
	}
}

// CleanTitle normalizes a title as the media kind's app does, for `clean_title` columns.
func CleanTitle(kind MediaKind, title string) string {
	if kind == MediaSeries {
		return series.CleanTitle(title)
	}
	return movie.CleanTitle(title)
}

// Qualities lists the media kind's quality names in its app's order.
func Qualities(kind MediaKind) []string {
	if kind == MediaSeries {
		return series.Qualities()
	}
	return movie.Qualities()
}
