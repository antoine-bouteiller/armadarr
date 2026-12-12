package grabbing

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing/evaluation"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

type releaseSources interface {
	List(context.Context) ([]indexers.Config, error)
	Search(context.Context, indexers.SearchKind, indexers.Tier, indexers.Query, indexers.Progress) (indexers.SearchResult, error)
	Fetch(context.Context, indexers.Release) (indexers.Torrent, error)
}
type destination interface {
	Session(int32) (downloadclients.Client, uuid.UUID, bool)
	AddIdentifiedToSession(context.Context, int32, uuid.UUID, downloadclients.Addition) (string, error)
}

// Domain evaluates release offers and coordinates accepted additions with activity tracking.
type Domain struct {
	submitting chan struct{}
	pool       *pgxpool.Pool
	sources    releaseSources
	clients    *downloadclients.Store
	queue      destination
	tracker    *activity.Store
	issues     *tasks.Reporter
	now        func() time.Time
}

// New binds grabbing to its stores, sources and running download queue.
func New(pool *pgxpool.Pool, sources releaseSources, clients *downloadclients.Store, queue destination, tracker *activity.Store) *Domain {
	return &Domain{submitting: make(chan struct{}, 1), pool: pool, sources: sources, clients: clients, queue: queue, tracker: tracker, issues: tasks.NewStore(pool).Reporter("grabbing.search_missing"), now: time.Now}
}

// Closed domain errors are safe to present to a caller.
var (
	ErrTarget             = errors.New("library target not found")
	ErrCorrectionRequired = errors.New("confirm the library item before grabbing")
	ErrUnavailable        = errors.New("default download client is unavailable")
	ErrSubmission         = errors.New("could not submit the release")
	ErrSearchFailed       = errors.New("release search failed; try again")
	errAutomaticStorage   = errors.New("could not read or record grab state")
)

// Target identifies one movie, season or episode in the catalog.
type Target struct {
	MovieID, SeriesID, EpisodeID int32
	Season                       *int32
}

// Offer stays on the server. Its indexer release may contain credentials.
type Offer struct {
	Release              indexers.Release
	IndexerName, Quality string
	AlsoListedBy         []string
	Media                activity.Media
	MatchesTarget        bool
	Reasons              []string
	Verdict              evaluation.Verdict
	SuggestedEpisodeIDs  []int32
	queryKind            indexers.MediaKind // retained for automatic submission's fresh assessment
	missingOnly          bool
}

type targetInfo struct {
	title  library.Title
	query  indexers.Query
	target Target
}

func titleQuery(title library.Title, alternates []string) indexers.Query {
	query := indexers.Query{Titles: append([]string{title.Title}, alternates...), TMDBID: title.TMDBID}
	if title.Year != nil {
		query.Year = int(*title.Year)
	}
	if title.IMDbID != nil {
		query.IMDbID = *title.IMDbID
	}
	return query
}

func (t Target) resolve(catalog *Catalog) (targetInfo, error) {
	if t.MovieID > 0 && t.SeriesID == 0 && t.EpisodeID == 0 && t.Season == nil {
		if movie := catalog.Movie(t.MovieID); movie != nil {
			query := titleQuery(movie.Title, movie.AlternateTitles)
			query.MediaKind = indexers.Movie
			return targetInfo{title: movie.Title, query: query, target: t}, nil
		}
	}
	if t.MovieID != 0 {
		return targetInfo{}, ErrTarget
	}
	if t.EpisodeID > 0 && t.SeriesID == 0 && t.Season == nil {
		if episode := catalog.Episode(t.EpisodeID); episode != nil {
			show := catalog.SeriesByID(episode.SeriesID)
			return t.seriesInfo(show, episode.SeasonNumber, episode.Number), nil
		}
	}
	if t.EpisodeID == 0 && t.SeriesID > 0 && t.Season != nil {
		show := catalog.SeriesByID(t.SeriesID)
		if show != nil && slices.ContainsFunc(show.Seasons, func(season library.Season) bool { return season.Number == *t.Season }) {
			return t.seriesInfo(show, *t.Season, 0), nil
		}
	}
	return targetInfo{}, ErrTarget
}

func (t Target) seriesInfo(show *CatalogSeries, season, episode int32) targetInfo {
	query := titleQuery(show.Title, show.AlternateTitles)
	query.MediaKind, query.TVDBID = indexers.Series, show.TVDBID
	query.HasSeason, query.Season, query.Episode = true, int(season), int(episode)
	return targetInfo{title: show.Title, query: query, target: t}
}

func (t Target) matches(catalog *Catalog, media activity.Media) bool {
	switch {
	case t.MovieID > 0:
		return media.MovieID == t.MovieID
	case t.EpisodeID > 0:
		return slices.Contains(media.EpisodeIDs, t.EpisodeID)
	case t.Season != nil && media.SeriesID == t.SeriesID:
		return slices.ContainsFunc(media.EpisodeIDs, func(id int32) bool {
			episode := catalog.Episode(id)
			return episode != nil && episode.SeasonNumber == *t.Season
		})
	}
	return false
}

func mediaOf(match MatchResult) activity.Media {
	if match.Status != MatchUnique {
		return activity.Media{}
	}
	if match.Movie != nil {
		return activity.Media{MovieID: match.Movie.ID}
	}
	media := activity.Media{SeriesID: match.Series.ID}
	for _, episode := range match.Episodes {
		media.EpisodeIDs = append(media.EpisodeIDs, episode.ID)
	}
	return media
}

// IdentifyPoll creates a catalog matcher for one successful queue poll.
func (d *Domain) IdentifyPoll() activity.Identify {
	var catalog *Catalog
	return func(ctx context.Context, item activity.Item, movie, series bool) (activity.Identification, error) {
		if catalog == nil {
			var err error
			catalog, err = LoadCatalog(ctx, d.pool, d.now())
			if err != nil {
				return activity.Identification{}, errAutomaticStorage
			}
		}
		var kinds []library.MediaKind
		if movie {
			kinds = append(kinds, library.MediaMovie)
		}
		if series {
			kinds = append(kinds, library.MediaSeries)
		}
		match := catalog.MatchKinds(item.Name, kinds...)
		return activity.Identification{Media: mediaOf(match), Ambiguous: match.Status == MatchAmbiguous || match.Status == MatchIncomplete}, nil
	}
}

// Interactive searches and assesses release listings without fetching any torrent. progress may be nil.
func (d *Domain) Interactive(ctx context.Context, target Target, progress indexers.Progress) ([]Offer, error) {
	catalog, err := LoadCatalog(ctx, d.pool, d.now())
	if err != nil {
		return nil, errAutomaticStorage
	}
	info, err := target.resolve(catalog)
	if err != nil {
		return nil, err
	}
	result, err := d.sources.Search(ctx, indexers.Interactive, indexers.Regular, info.query, progress)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if errors.Is(err, indexers.ErrPrecondition) {
		return nil, nil // no eligible source, not an outage
	}
	if err != nil {
		return nil, errAutomaticStorage
	}
	if len(result.Outcomes) > 0 && !slices.ContainsFunc(result.Outcomes, func(outcome indexers.Outcome) bool {
		return outcome.Failure == "" && !outcome.Skipped
	}) {
		return nil, ErrSearchFailed
	}
	var offers []Offer
	// Keep the interactive profile scope independent of the automatic workflows.
	err = d.assessBatch(ctx, "", func(batch *assessment) error {
		fresh, err := target.resolve(batch.catalog)
		if err != nil {
			return err
		}
		for _, release := range result.Releases {
			offer, _, err := batch.assess(ctx, release, &fresh, nil, "")
			if err != nil {
				return err
			}
			offers = append(offers, offer)
		}
		return nil
	})
	return offers, err
}
