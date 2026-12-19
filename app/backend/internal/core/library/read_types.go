package library

import (
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

// Title holds the catalog fields common to movies and series. OriginalLanguage is the effective
// one: OriginalLanguageOverride when set, TMDBOriginalLanguage otherwise.
type Title struct {
	ID                       int32
	TMDBID                   int32
	IMDbID                   *string
	Title                    string
	Year                     *int32
	Overview                 string
	Overviews                map[string]string
	PosterPath               *string
	RuntimeMinutes           *int32
	TMDBRating               *float32 // Out of 10. Both TMDB fields are nil when TMDB has no votes.
	TMDBVotes                *int32
	OriginalLanguage         string
	TMDBOriginalLanguage     string
	OriginalLanguageOverride string
	MetadataLanguage         string
	Path                     string
	QualityProfileID         int32
	AddedAt                  time.Time
	RefreshedAt              *time.Time
}

// Movie is a catalogued movie. File and Issues are populated by GetMovie only.
type Movie struct {
	Title
	MinimumAvailability MinimumAvailability
	InCinemasOn         *time.Time
	DigitalReleaseOn    *time.Time
	PhysicalReleaseOn   *time.Time
	Available           bool // Release threshold met, independently of any issues or file.
	HasFile             bool
	Missing             bool
	File                *MediaFile
	Issues              []tasks.StoredIssue
}

// Series is a catalogued series. Seasons and Issues are populated by GetSeries only.
type Series struct {
	Title
	TVDBID       int32
	Status       SeriesStatus
	SeriesType   SeriesType
	SeasonFolder bool
	Availability Availability
	Seasons      []Season
	Issues       []tasks.StoredIssue
}

// Availability summarizes file coverage among aired episodes.
type Availability string

// The supported episode coverage states for seasons and series.
const (
	Upcoming  Availability = "upcoming"
	Missing   Availability = "missing"
	Partial   Availability = "partial"
	Available Availability = "available"
)

// Season describes a catalogued TVDB aired-order season and its episodes.
type Season struct {
	Number       int32
	Selected     bool
	Availability Availability
	Episodes     []Episode
}

// Episode describes a TVDB aired-order episode and its linked file, if present.
type Episode struct {
	ID             int32
	TVDBID         int32
	Number         int32
	AbsoluteNumber *int32
	Title          string
	Overview       string
	AiredAt        *time.Time
	RuntimeMinutes *int32
	Missing        bool
	File           *MediaFile
}

// MediaFile holds the catalogued stat, parsed quality and optional probe snapshot of a video.
type MediaFile struct {
	ID              int32
	Path            string
	SizeBytes       int64
	ModifiedAt      time.Time
	AddedAt         time.Time
	Quality         string
	QualityRevision int32
	ReleaseGroup    *string
	Edition         *string
	SceneName       *string
	Snapshot        *ffprobe.Snapshot
	// TranscodePending is true until transcoding has decided the file.
	TranscodePending bool
	Subtitles        []SubtitleFile
}

// SubtitleFile describes a catalogued sidecar. Embedded tracks are in Snapshot.
type SubtitleFile struct {
	ID                 int32
	Path               string
	Language           string
	Format             string
	Forced             bool
	HearingImpaired    bool
	Origin             string
	SizeBytes          int64
	ModifiedAt         time.Time
	Verdict            string // Empty for a row without a verdict.
	Provider           string // Empty unless attributed to a provider.
	ProviderSubtitleID string
	Device, Inode      *uint64       // Nil until the catalog has observed the identity.
	Generation         *FileIdentity // Fresh identity at full precision, or nil if the row no longer matches disk.
}
