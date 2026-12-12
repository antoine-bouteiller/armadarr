package grabbing

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing/evaluation"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

type assessment struct {
	domain       *Domain
	catalog      *Catalog
	now          time.Time
	reservations []activity.Link
	profiles     map[int32]*evaluation.Profile
	sources      map[int32]indexers.Config
	timeouts     patternTimeouts // nil for a submission recheck, which is not a complete batch
}

func (d *Domain) batch(ctx context.Context) (*assessment, error) {
	now := d.now()
	catalog, err := LoadCatalog(ctx, d.pool, now)
	if err != nil {
		return nil, errAutomaticStorage
	}
	links, err := d.tracker.Reservations(ctx)
	if err != nil {
		return nil, errAutomaticStorage
	}
	configs, err := d.sources.List(ctx)
	if err != nil {
		return nil, errAutomaticStorage
	}
	sources := make(map[int32]indexers.Config, len(configs))
	for _, config := range configs {
		sources[config.ID] = config
	}
	return &assessment{domain: d, catalog: catalog, now: now, reservations: links, profiles: make(map[int32]*evaluation.Profile), sources: sources}, nil
}

type patternTimeouts map[int32]map[string]tasks.Issue

func (d *Domain) assessBatch(ctx context.Context, scope string, evaluate func(*assessment) error) error {
	batch, err := d.batch(ctx)
	if err != nil {
		return err
	}
	batch.timeouts = make(patternTimeouts)
	if err := evaluate(batch); err != nil {
		return err
	}
	return batch.timeouts.reconcile(ctx, d.issues, scope)
}

func (b *assessment) recordTimeouts(profileID int32, issues []evaluation.Issue) {
	if b.timeouts == nil {
		return
	}
	bySubject := b.timeouts[profileID]
	if bySubject == nil {
		bySubject = make(map[string]tasks.Issue)
		b.timeouts[profileID] = bySubject
	}
	for _, issue := range issues {
		// An opaque stable identifier deduplicates the same pattern across offers and files,
		// without publishing regexes or profile names/spec labels supplied by a guide.
		digest := sha256.Sum256(fmt.Appendf(nil, "%q %q %q", issue.FormatName, issue.Specification, issue.Pattern))
		subject := fmt.Sprintf("Pattern %x", digest[:8])
		bySubject[subject] = tasks.Issue{Subject: subject, Reason: "release_pattern_timeout"}
	}
}

func (timeouts patternTimeouts) reconcile(ctx context.Context, reporter *tasks.Reporter, scope string) error {
	for profileID, bySubject := range timeouts {
		issues := make([]tasks.Issue, 0, len(bySubject))
		for _, issue := range bySubject {
			issues = append(issues, issue)
		}
		if err := reporter.Reconcile(ctx, fmt.Sprintf("%sprofile/%d", scope, profileID), issues); err != nil {
			return errAutomaticStorage
		}
	}
	return nil
}

func parsedFacts(parsed ParsedRelease, name string, size int64, original string) evaluation.Facts {
	facts := evaluation.Facts{Parsed: parsed.Movie != nil || parsed.Episode != nil, Title: name, ReleaseGroup: parsed.ReleaseGroup(), Quality: parsed.Quality(), Languages: parsed.Languages(original), SizeBytes: size}
	if parsed.Episode != nil {
		facts.ReleaseType = parsed.Episode.ReleaseType
	}
	return facts
}

func existingFile(file *library.MediaFile, kind library.MediaKind, original string) *evaluation.ExistingFile {
	if file == nil {
		return nil
	}
	base := filepath.Base(file.Path)
	name := base
	var parsed ParsedRelease
	if file.SceneName != nil && *file.SceneName != "" {
		name = *file.SceneName
		parsed = ParseRelease(name, kind)
	}
	if parsed.Movie == nil && parsed.Episode == nil {
		if kind == library.MediaSeries {
			if episode, ok := parser.ParseEpisodePath(filepath.ToSlash(file.Path)); ok {
				parsed = ParsedRelease{Kind: kind, Episode: &episode}
			}
		} else {
			parsed = ParseRelease(base, kind)
		}
	}
	facts := parsedFacts(parsed, name, file.SizeBytes, original)
	facts.Quality = parser.QualityByName(parser.MediaKind(kind), file.Quality)
	facts.Quality.Version = int(file.QualityRevision)
	if file.ReleaseGroup != nil && *file.ReleaseGroup != "" {
		facts.ReleaseGroup = *file.ReleaseGroup
	}
	return &evaluation.ExistingFile{ID: file.ID, Facts: facts}
}

func overlaps(left, right activity.Media) bool {
	if left.MovieID != 0 {
		return left.MovieID == right.MovieID
	}
	return left.SeriesID != 0 && left.SeriesID == right.SeriesID && slices.ContainsFunc(left.EpisodeIDs, func(id int32) bool { return slices.Contains(right.EpisodeIDs, id) })
}

func sameMedia(left, right activity.Media) bool {
	return left.MovieID == right.MovieID && left.SeriesID == right.SeriesID && len(left.EpisodeIDs) == len(right.EpisodeIDs) && slices.Equal(sortedIDs(left.EpisodeIDs), sortedIDs(right.EpisodeIDs))
}

func sortedIDs(ids []int32) []int32 {
	sorted := slices.Clone(ids)
	slices.Sort(sorted)
	return sorted
}

func (b *assessment) reserved(media activity.Media) bool {
	return slices.ContainsFunc(b.reservations, func(link activity.Link) bool { return overlaps(link.Media, media) })
}

func (b *assessment) wanted(media activity.Media, missingOnly bool) int {
	if media.MovieID != 0 {
		movie := b.catalog.Movie(media.MovieID)
		if movie != nil && movie.Available && (!missingOnly || movie.Missing) {
			return 1
		}
		return 0
	}
	count := 0
	for _, id := range media.EpisodeIDs {
		episode := b.catalog.Episode(id)
		if episode != nil && episode.Selected && episode.AiredAt != nil && !episode.AiredAt.After(b.now) && (!missingOnly || episode.Missing) {
			count++
		}
	}
	return count
}

func (b *assessment) assess(ctx context.Context, release indexers.Release, target *targetInfo, correction *activity.Media, queryKind indexers.MediaKind) (Offer, evaluation.Candidate, error) {
	config := b.sources[release.IndexerID]
	offer := Offer{Release: release, IndexerName: config.Name, queryKind: queryKind}
	for _, id := range release.AlsoListedBy {
		if other, ok := b.sources[id]; ok {
			offer.AlsoListedBy = append(offer.AlsoListedBy, other.Name)
		}
	}
	matched, title := b.matchForAssessment(release.Title, target, queryKind, config.AdmittedMediaKinds)
	offer.Media = mediaOf(matched)
	offer.MatchesTarget = matched.Status == MatchUnique
	if target == nil && !offer.MatchesTarget {
		return offer, evaluation.Candidate{}, nil
	}
	media := offer.Media
	if target != nil && !target.target.matches(b.catalog, media) {
		offer.MatchesTarget = false
		offer.Reasons = append(offer.Reasons, "wrong_or_unmatched")
		media = b.searchedCoverage(target.target, matched)
		offer.SuggestedEpisodeIDs = media.EpisodeIDs
	}
	if correction != nil {
		if offer.MatchesTarget && !sameMedia(media, *correction) {
			return offer, evaluation.Candidate{}, ErrCorrectionRequired
		}
		media, offer.Media = *correction, *correction
	}
	verdict, quality, err := b.evaluate(ctx, title, matched.Parsed, release, media)
	if err != nil {
		return offer, evaluation.Candidate{}, err
	}
	offer.Verdict, offer.Quality = verdict, quality
	for _, reason := range verdict.Reasons {
		offer.Reasons = append(offer.Reasons, labelReason(reason))
	}
	coverage := media.EpisodeIDs
	if media.MovieID != 0 {
		coverage = []int32{media.MovieID}
	}
	candidate := evaluation.Candidate{
		Verdict: verdict, Kind: parser.MediaKind(matched.Kind), Coverage: coverage,
		FullPack: matched.Parsed.Episode != nil && matched.Parsed.Episode.FullSeason, Wanted: b.wanted(media, false),
		SourcePriority: config.Priority, IndexerID: release.IndexerID, ReleaseName: release.Title,
	}
	return offer, candidate, nil
}

func (b *assessment) matchForAssessment(name string, target *targetInfo, queryKind indexers.MediaKind, sourceKinds []indexers.MediaKind) (MatchResult, library.Title) {
	if target != nil {
		return b.catalog.Match(name, library.MediaKind(target.query.MediaKind)), target.title
	}
	var kinds []library.MediaKind
	switch {
	case queryKind != "":
		kinds = []library.MediaKind{library.MediaKind(queryKind)}
	case len(sourceKinds) == 0:
		kinds = []library.MediaKind{library.MediaMovie, library.MediaSeries}
	default:
		for _, kind := range sourceKinds {
			kinds = append(kinds, library.MediaKind(kind))
		}
	}
	matched := b.catalog.MatchKinds(name, kinds...)
	switch {
	case matched.Movie != nil:
		return matched, matched.Movie.Title
	case matched.Series != nil:
		return matched, matched.Series.Title
	default:
		return matched, library.Title{}
	}
}

func (b *assessment) evaluate(ctx context.Context, title library.Title, parsed ParsedRelease, release indexers.Release, media activity.Media) (evaluation.Verdict, string, error) {
	profile := b.profiles[title.QualityProfileID]
	if profile == nil {
		var err error
		profile, err = evaluation.LoadProfile(ctx, b.domain.pool, title.QualityProfileID)
		if err != nil {
			return evaluation.Verdict{}, "", errAutomaticStorage
		}
		b.profiles[title.QualityProfileID] = profile
	}
	original, _, _ := strings.Cut(strings.ToLower(title.OriginalLanguage), "-")
	input := b.evaluateCoverage(media, original)
	input.Now, input.OriginalLanguage, input.RuntimeMinutes = b.now, original, title.RuntimeMinutes
	input.Facts = parsedFacts(parsed, release.Title, release.SizeBytes, original)
	if media.MovieID != 0 || media.SeriesID != 0 {
		var err error
		input.Blocklisted, err = b.domain.tracker.Blocked(ctx, media, release.Title, release.IndexerID, release.InfoHash)
		if err != nil {
			return evaluation.Verdict{}, "", errAutomaticStorage
		}
	}
	verdict := profile.Evaluate(input)
	b.recordTimeouts(title.QualityProfileID, verdict.Score.Issues)
	verdict.Score.Issues = nil // never return diagnostic text with an offer
	quality := input.Facts.Quality.Name
	if quality == "" {
		quality = "Unknown"
	}
	return verdict, quality, nil
}

func (b *assessment) evaluateCoverage(media activity.Media, original string) evaluation.Input {
	var input evaluation.Input
	if media.MovieID != 0 {
		input.File = existingFile(b.catalog.Movie(media.MovieID).File, library.MediaMovie, original)
		input.Reserved = b.reserved(media)
		return input
	}
	for _, id := range media.EpisodeIDs {
		episode := b.catalog.Episode(id)
		coverage := activity.Media{SeriesID: episode.SeriesID, EpisodeIDs: []int32{id}}
		input.Episodes = append(input.Episodes, evaluation.Episode{
			ID: id, AiredAt: episode.AiredAt, RuntimeMinutes: episode.RuntimeMinutes,
			File: existingFile(episode.File, library.MediaSeries, original), Reserved: b.reserved(coverage),
		})
	}
	return input
}

func labelReason(reason evaluation.Reason) string {
	switch {
	case reason.EpisodeID != 0:
		return fmt.Sprintf("%s (episode %d)", reason.Code, reason.EpisodeID)
	case reason.FileID != 0:
		return fmt.Sprintf("%s (file %d)", reason.Code, reason.FileID)
	default:
		return string(reason.Code)
	}
}

// Keep the parsed attribution visible for a wrong row, but score against the proposed manual correction.
func (b *assessment) searchedCoverage(target Target, matched MatchResult) activity.Media {
	switch {
	case target.MovieID > 0:
		return activity.Media{MovieID: target.MovieID}
	case target.EpisodeID > 0:
		episode := b.catalog.Episode(target.EpisodeID)
		return activity.Media{SeriesID: episode.SeriesID, EpisodeIDs: []int32{episode.ID}}
	default:
		return activity.Media{SeriesID: target.SeriesID, EpisodeIDs: b.suggestedEpisodes(target.SeriesID, matched.Parsed.Episode)}
	}
}

func (b *assessment) suggestedEpisodes(seriesID int32, parsed *parser.Episode) []int32 {
	if parsed == nil {
		return nil
	}
	show := b.catalog.SeriesByID(seriesID)
	ids, _ := parser.MatchEpisodes(string(show.SeriesType), *parsed, b.catalog.parserEpisodes[seriesID])
	return ids
}

type automaticRelease struct {
	indexers.Release
	queryKind indexers.MediaKind
}

func (d *Domain) winners(ctx context.Context, releases []indexers.Release) ([]Offer, error) {
	listings := make([]automaticRelease, 0, len(releases))
	for _, release := range releases {
		listings = append(listings, automaticRelease{Release: release})
	}
	var winners []Offer
	err := d.assessBatch(ctx, "rss/", func(batch *assessment) error {
		var err error
		winners, err = batch.chooseWinners(ctx, listings, nil)
		return err
	})
	return winners, err
}

func (b *assessment) chooseWinners(ctx context.Context, listings []automaticRelease, wanted func(activity.Media) int) ([]Offer, error) {
	client, err := b.domain.clients.Default(ctx)
	if err != nil && !errors.Is(err, downloadclients.ErrClientNotFound) {
		return nil, errAutomaticStorage
	}
	var links []activity.Link
	offers := make([]Offer, 0, len(listings))
	candidates := make([]evaluation.Candidate, 0, len(listings))
	for i, release := range listings {
		offer, candidate, err := b.assess(ctx, release.Release, nil, nil, release.queryKind)
		if err != nil {
			return nil, err
		}
		if !offer.MatchesTarget {
			continue
		}
		hash := strings.ToLower(release.InfoHash)
		if hash != "" && b.domain.tracker.Present(client.ID, hash) {
			if links == nil {
				links, err = b.domain.tracker.Links(ctx, client.ID)
				if err != nil {
					return nil, errAutomaticStorage
				}
			}
			if !slices.ContainsFunc(links, func(link activity.Link) bool { return link.MatchesID(hash) && sameMedia(link.Media, offer.Media) }) {
				continue
			}
		}
		if wanted != nil {
			candidate.Wanted = wanted(offer.Media)
		}
		candidate.ListingOrder = i
		offers = append(offers, offer)
		candidates = append(candidates, candidate)
	}
	var winners []Offer
	for _, i := range evaluation.Choose(candidates) {
		winners = append(winners, offers[i])
	}
	return winners, nil
}
