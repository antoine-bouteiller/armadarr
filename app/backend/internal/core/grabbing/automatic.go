package grabbing

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

const searchMissingTask tasks.TaskName = "grabbing.search_missing"

// Register makes the daily missing search available to the task manager, including Run now.
func (d *Domain) Register(manager *tasks.Manager) {
	manager.Register(tasks.Job{
		Name:     searchMissingTask,
		Schedule: "0 6 * * *",
		Run:      func(ctx context.Context, _ *tasks.Report) error { return d.searchMissing(ctx) },
	})
}

// Evaluate considers the complete RSS batch before fetching any winning release.
func (d *Domain) Evaluate(ctx context.Context, batch []indexers.Release) error {
	if len(batch) == 0 {
		return ctx.Err()
	}
	winners, err := d.winners(ctx, batch)
	if err != nil {
		return err
	}
	return d.submitWinners(ctx, winners, false)
}

// ApprovedTitle identifies a library title and the season numbers approved for this request.
type ApprovedTitle struct {
	Kind      library.MediaKind
	LibraryID int32
	Seasons   []int32
}

// SearchApproved searches for missing releases for the approved movie or seasons.
func (d *Domain) SearchApproved(ctx context.Context, title ApprovedTitle) error {
	return d.searchMissingIn(ctx, &title)
}

func (d *Domain) searchMissing(ctx context.Context) error {
	return d.searchMissingIn(ctx, nil)
}

func (d *Domain) searchMissingIn(ctx context.Context, approved *ApprovedTitle) error {
	catalog, err := LoadCatalog(ctx, d.pool, d.now())
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return errAutomaticStorage
	}
	targets, uncovered := missingSearchTargets(catalog, approved)
	var missing []activity.Media
	var timeouts patternTimeouts
	if approved == nil {
		missing = uncovered.items(catalog)
		// Every daily phase and tier contributes to one Missing diagnostic set.
		timeouts = make(patternTimeouts)
	}
	var failed error
	for _, tier := range []indexers.Tier{indexers.Regular, indexers.LastResort} {
		var offers []automaticRelease
		for _, target := range targets {
			if !target.uncovered(uncovered) {
				continue
			}
			offers, err = d.collectMissing(ctx, catalog, offers, tier, target, nil)
			if err != nil {
				return err
			}
		}
		winners, err := d.missingWinners(ctx, offers, uncovered, timeouts)
		if err != nil {
			return err
		}
		seasonCoverage := make(map[int32]bool)
		for _, winner := range winners {
			for _, id := range winner.Media.EpisodeIDs {
				seasonCoverage[id] = true
			}
		}
		seasonOffers := len(offers)
		for _, target := range targets {
			for _, episode := range target.episodes {
				if !uncovered.episodes[episode.ID] || seasonCoverage[episode.ID] {
					continue
				}
				offers, err = d.collectMissing(ctx, catalog, offers, tier, target, &episode)
				if err != nil {
					return err
				}
			}
		}
		if len(offers) > seasonOffers {
			winners, err = d.missingWinners(ctx, offers, uncovered, timeouts)
			if err != nil {
				return err
			}
		}
		err = d.submitWinners(ctx, winners, true)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, errAutomaticStorage) {
			return err
		}
		failed = errors.Join(failed, err)
		// A failed submission is not a reason to look for another torrent this run.
		for _, winner := range winners {
			if winner.Media.MovieID != 0 {
				uncovered.movies[winner.Media.MovieID] = false
			}
			for _, id := range winner.Media.EpisodeIDs {
				uncovered.episodes[id] = false
			}
		}
	}
	if approved != nil {
		return failed // a scoped run cannot reconcile the daily diagnostic sets
	}
	return errors.Join(failed, timeouts.reconcile(ctx, d.issues, "missing/"), d.reconcileNothingGrabbed(ctx, catalog, missing))
}

const nothingGrabbedScope = "missing/nothing_grabbed"

// An item still Missing and not reserved after the run got nothing, including when its winner's submission failed.
func (d *Domain) reconcileNothingGrabbed(ctx context.Context, catalog *Catalog, missing []activity.Media) error {
	links, err := d.tracker.Reservations(ctx)
	if err != nil {
		return errAutomaticStorage
	}
	var issues []tasks.Issue
	for _, item := range missing {
		if slices.ContainsFunc(links, func(link activity.Link) bool { return overlaps(link.Media, item) }) {
			continue
		}
		var subject string
		if item.MovieID != 0 {
			subject = titleLabel(catalog.moviesByID[item.MovieID].Title)
		} else {
			episode := catalog.episodesByID[item.EpisodeIDs[0]]
			subject = fmt.Sprintf("%s S%02dE%02d", titleLabel(catalog.seriesByID[item.SeriesID].Title), episode.SeasonNumber, episode.Number)
		}
		issues = append(issues, tasks.Issue{Subject: subject, Reason: "nothing_grabbed"})
	}
	if err := d.issues.Reconcile(ctx, nothingGrabbedScope, issues); err != nil {
		return errAutomaticStorage
	}
	return nil
}

// The TMDB token keeps two titles of the same name and year apart.
func titleLabel(title library.Title) string {
	if title.Year == nil {
		return fmt.Sprintf("%s {tmdb-%d}", title.Title, title.TMDBID)
	}
	return fmt.Sprintf("%s (%d) {tmdb-%d}", title.Title, *title.Year, title.TMDBID)
}

func (d *Domain) missingWinners(ctx context.Context, offers []automaticRelease, uncovered missingCoverage, timeouts patternTimeouts) ([]Offer, error) {
	if len(offers) == 0 {
		return nil, ctx.Err()
	}
	batch, err := d.batch(ctx)
	if err != nil {
		return nil, err
	}
	batch.timeouts = timeouts
	return batch.chooseWinners(ctx, offers, uncovered.count)
}

func (d *Domain) submitWinners(ctx context.Context, winners []Offer, missingOnly bool) error {
	var failed error
	for _, winner := range winners {
		if err := ctx.Err(); err != nil {
			return err
		}
		winner.missingOnly = missingOnly
		_, err := d.submitAutomatic(ctx, winner)
		if errors.Is(err, errAutomaticStorage) {
			return err
		}
		failed = errors.Join(failed, err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return failed
}

// A true entry is a missing target. A false entry was covered by an earlier
// tier's winner, even when submission failed. A pack must not overlap it.
type missingCoverage struct {
	movies, episodes map[int32]bool
}

func (m missingCoverage) count(media activity.Media) int {
	if media.MovieID != 0 {
		if m.movies[media.MovieID] {
			return 1
		}
		return 0
	}
	count := 0
	for _, id := range media.EpisodeIDs {
		if missing, tracked := m.episodes[id]; tracked {
			if !missing {
				return 0
			}
			count++
		}
	}
	return count
}

// A target is either a movie or a season and its individual gaps.
type missingSearchTarget struct {
	target   Target
	query    indexers.Query
	episodes []library.Episode
}

// items lists every target movie and episode, before any tier marks one covered.
func (m missingCoverage) items(catalog *Catalog) []activity.Media {
	items := make([]activity.Media, 0, len(m.movies)+len(m.episodes))
	for id := range m.movies {
		items = append(items, activity.Media{MovieID: id})
	}
	for id := range m.episodes {
		items = append(items, activity.Media{SeriesID: catalog.episodesByID[id].SeriesID, EpisodeIDs: []int32{id}})
	}
	return items
}

func (t missingSearchTarget) uncovered(m missingCoverage) bool {
	if t.target.MovieID != 0 {
		return m.movies[t.target.MovieID]
	}
	return slices.ContainsFunc(t.episodes, func(episode library.Episode) bool { return m.episodes[episode.ID] })
}

func missingSearchTargets(catalog *Catalog, approved *ApprovedTitle) ([]missingSearchTarget, missingCoverage) {
	var targets []missingSearchTarget
	missing := missingCoverage{movies: make(map[int32]bool), episodes: make(map[int32]bool)}
	for _, movie := range catalog.Movies() {
		if !movie.Missing || !approved.includesTitle(library.MediaMovie, movie.ID) {
			continue
		}
		query := titleQuery(movie.Title, movie.AlternateTitles)
		query.MediaKind = indexers.Movie
		missing.movies[movie.ID] = true
		targets = append(targets, missingSearchTarget{target: Target{MovieID: movie.ID}, query: query})
	}
	for _, show := range catalog.Series() {
		if !approved.includesTitle(library.MediaSeries, show.ID) {
			continue
		}
		for _, season := range show.Seasons {
			if !season.Selected || !approved.includesSeason(season.Number) {
				continue
			}
			var gaps []library.Episode
			for _, episode := range season.Episodes {
				if episode.Missing {
					gaps = append(gaps, episode)
					missing.episodes[episode.ID] = true
				}
			}
			if len(gaps) == 0 {
				continue
			}
			query := titleQuery(show.Title, show.AlternateTitles)
			seasonNumber := season.Number
			query.MediaKind, query.TVDBID = indexers.Series, show.TVDBID
			query.HasSeason, query.Season = true, int(seasonNumber)
			targets = append(targets, missingSearchTarget{
				target: Target{SeriesID: show.ID, Season: &seasonNumber}, query: query, episodes: gaps,
			})
		}
	}
	return targets, missing
}

func (s *ApprovedTitle) includesTitle(kind library.MediaKind, id int32) bool {
	return s == nil || s.Kind == kind && s.LibraryID == id
}

func (s *ApprovedTitle) includesSeason(number int32) bool {
	return s == nil || slices.Contains(s.Seasons, number)
}

func (d *Domain) collectMissing(ctx context.Context, catalog *Catalog, offers []automaticRelease, tier indexers.Tier, target missingSearchTarget, episode *library.Episode) ([]automaticRelease, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	query, searched := target.query, target.target
	if episode != nil {
		query.Episode = int(episode.Number)
		searched = Target{EpisodeID: episode.ID}
	}
	result, err := d.sources.Search(ctx, indexers.Automatic, tier, query, nil)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if errors.Is(err, indexers.ErrPrecondition) {
		return offers, nil // no eligible source in this tier
	}
	if err != nil {
		return nil, errAutomaticStorage
	}
	for _, release := range result.Releases {
		// An indexer's response must match the query by name and coverage, not by searched IDs.
		match := catalog.Match(release.Title, library.MediaKind(query.MediaKind))
		if searched.matches(catalog, mediaOf(match)) {
			offers = append(offers, automaticRelease{Release: release, queryKind: query.MediaKind})
		}
	}
	return offers, nil
}
