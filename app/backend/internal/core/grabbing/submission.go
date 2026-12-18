package grabbing

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients/qbittorrent"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
)

const blocklistedReason = "blocklisted"

type submission struct {
	target       *Target
	expected     *Offer
	acknowledged []string
	correction   *activity.Media
}

// SubmitManual rechecks a server-held offer and returns a refreshed row if it needs another decision.
func (d *Domain) SubmitManual(ctx context.Context, target Target, release indexers.Release, acknowledged []string, correction *activity.Media) (string, *Offer, error) {
	return d.submit(ctx, release, submission{target: &target, acknowledged: acknowledged, correction: correction})
}

func (d *Domain) submitAutomatic(ctx context.Context, winner Offer) (string, error) {
	id, _, err := d.submit(ctx, winner.Release, submission{expected: &winner})
	return id, err
}

func (d *Domain) submit(ctx context.Context, release indexers.Release, request submission) (id string, updated *Offer, err error) {
	select {
	case d.submitting <- struct{}{}:
		defer func() { <-d.submitting }()
	case <-ctx.Done():
		return "", nil, ctx.Err()
	}
	defer func() {
		if id == "" && ctx.Err() != nil {
			id, updated, err = "", nil, ctx.Err()
		}
	}()
	client, err := d.defaultClient(ctx)
	if err != nil {
		return "", nil, err
	}
	var expected uuid.UUID
	var source *indexers.Torrent
	phase := func(locked *activity.Locked) error {
		current, err := d.defaultClient(ctx)
		if err != nil {
			return err
		}
		running, generation, ok := d.queue.Session(client.ID)
		if !ok || !current.SameSessionConfig(running) || expected != uuid.Nil && expected != generation {
			return ErrUnavailable
		}
		batch, err := d.batch(ctx)
		if err != nil {
			return err
		}
		offer, err := batch.assessSubmission(ctx, release, request)
		if err != nil {
			return err
		}
		manual := request.target != nil
		if d.tracker.Unresolved(offer.Media, strings.ToLower(release.InfoHash)) {
			return unresolvedSubmission(manual)
		}
		if !locked.Ready(generation) {
			return ErrUnavailable
		}
		if manual && !offer.MatchesTarget && request.correction == nil {
			updated = &offer
			return nil
		}
		if !manual && (!offer.MatchesTarget || !sameMedia(request.expected.Media, offer.Media) || batch.wanted(offer.Media, request.expected.missingOnly) == 0) {
			return nil
		}
		links, err := d.tracker.Links(ctx, client.ID)
		if err != nil {
			return errAutomaticStorage
		}
		identity := submissionIdentity{locked: locked, links: links, media: offer.Media, manual: manual}
		if existing, handled, err := identity.check(strings.ToLower(release.InfoHash)); handled {
			id = existing
			return err
		}
		if !manual && !offer.Verdict.Eligible() {
			return nil
		}
		if manual && unacknowledged(offer.Reasons, request.acknowledged) {
			updated = &offer
			return nil
		}
		if !batch.sources[release.IndexerID].Enabled {
			return ErrUnavailable
		}

		if source == nil {
			expected = generation
			return nil
		}
		id, updated, err = d.deliver(ctx, running, expected, identity, offer, request.acknowledged, *source)
		return err
	}
	if err := d.tracker.WithClient(ctx, client.ID, phase); err != nil || expected == uuid.Nil {
		return id, updated, err
	}
	fetched, err := d.sources.Fetch(ctx, release)
	if errors.Is(err, indexers.ErrStorage) {
		return "", nil, errAutomaticStorage
	}
	if err != nil {
		return "", nil, ErrSubmission
	}
	source = &fetched
	err = d.tracker.WithClient(ctx, client.ID, phase)
	return id, updated, err
}

func (d *Domain) defaultClient(ctx context.Context) (downloadclients.Client, error) {
	client, err := d.clients.Default(ctx)
	switch {
	case errors.Is(err, downloadclients.ErrClientNotFound):
		return client, ErrUnavailable
	case err != nil:
		return client, errAutomaticStorage
	case client.Kind != downloadclients.KindQbittorrent:
		return client, ErrUnavailable
	default:
		return client, nil
	}
}

func (b *assessment) assessSubmission(ctx context.Context, release indexers.Release, request submission) (Offer, error) {
	var target *targetInfo
	var correction *activity.Media
	if request.target != nil {
		info, err := request.target.resolve(b.catalog)
		if err != nil {
			return Offer{}, err
		}
		target = &info
		if request.correction != nil {
			media, ok := correctedMedia(b.catalog, *request.target, *request.correction)
			if !ok {
				return Offer{}, ErrCorrectionRequired
			}
			correction = &media
		}
	}
	var kind indexers.MediaKind
	if request.expected != nil {
		kind = request.expected.queryKind
	}
	offer, _, err := b.assess(ctx, release, target, correction, kind)
	return offer, err
}

type submissionIdentity struct {
	locked *activity.Locked
	links  []activity.Link
	media  activity.Media
	manual bool
}

func (identity submissionIdentity) check(itemID string) (id string, handled bool, err error) {
	if itemID == "" {
		return "", false, nil
	}
	present := identity.locked.Present(itemID)
	for _, link := range identity.links {
		if !link.MatchesID(itemID) {
			continue
		}
		if link.Pending {
			if identity.manual {
				return "", true, ErrSubmission
			}
			return "", true, nil
		}
		if present && sameMedia(link.Media, identity.media) {
			return link.ItemID, true, nil
		}
	}
	if present {
		if !identity.manual {
			return "", true, nil
		}
		return "", true, ErrSubmission
	}
	return "", false, nil
}

func unresolvedSubmission(manual bool) error {
	if manual {
		return ErrSubmission
	}
	return nil
}

func (d *Domain) deliver(ctx context.Context, client downloadclients.Client, session uuid.UUID, identity submissionIdentity, offer Offer, acknowledged []string, source indexers.Torrent) (string, *Offer, error) {
	var settings qbittorrent.Settings
	if err := json.Unmarshal(client.Settings, &settings); err != nil {
		return "", nil, ErrUnavailable
	}
	category := settings.SeriesCategory
	if offer.Media.MovieID != 0 {
		category = settings.MovieCategory
	}
	release := offer.Release
	addition := downloadclients.Addition{Magnet: source.Magnet, TorrentFile: source.File, Category: category}
	hashes, err := qbittorrent.TorrentIDs(addition)
	if err != nil {
		return "", nil, ErrSubmission
	}
	if d.tracker.Unresolved(offer.Media, hashes...) {
		return "", nil, unresolvedSubmission(identity.manual)
	}
	for _, hash := range hashes {
		if id, handled, err := identity.check(hash); handled {
			return id, nil, err
		}
	}
	blocked, err := d.tracker.Blocked(ctx, offer.Media, release.Title, release.IndexerID, hashes...)
	if err != nil {
		return "", nil, errAutomaticStorage
	}
	if blocked && !slices.Contains(acknowledged, blocklistedReason) {
		if identity.manual {
			offer.Reasons = append(offer.Reasons, blocklistedReason)
			return "", &offer, nil
		}
		return "", nil, nil
	}
	var itemID string
	var dispatched bool
	var addErr error
	if err := d.clients.WithDefault(ctx, func(current downloadclients.Client) {
		if !current.SameSessionConfig(client) {
			return
		}
		dispatched = true
		itemID, addErr = d.queue.AddIdentifiedToSession(ctx, client.ID, session, addition)
	}); err != nil {
		if errors.Is(err, downloadclients.ErrClientNotFound) {
			return "", nil, ErrUnavailable
		}
		return "", nil, errAutomaticStorage
	}
	if !dispatched {
		return "", nil, ErrUnavailable
	}
	if addErr != nil {
		if !downloadclients.DefiniteAddRefusal(addErr) {
			identity.locked.UncertainGrab(offer.Media, hashes)
		}
		return "", nil, ErrSubmission
	}
	origin := "automatic"
	if identity.manual {
		origin = "manual"
	}
	title, indexer := offer.DisplayNames()
	if itemID == "" && len(hashes) == 1 {
		itemID = hashes[0]
	}
	if !slices.Contains(hashes, itemID) {
		identity.locked.UncertainGrab(offer.Media, hashes)
		return "", nil, ErrSubmission
	}
	grab := activity.Grab{Media: offer.Media, ClientID: client.ID, IndexerID: release.IndexerID, ItemID: itemID, InfoHash: itemID, SourceTitle: title, ListingTitle: release.Title, ClientName: client.Name, IndexerName: indexer, Quality: offer.Quality, Origin: origin, SizeBytes: release.SizeBytes}
	if offer.Verdict.Score.Known {
		grab.Score = &offer.Verdict.Score.Value
	}
	for _, hash := range hashes {
		if hash != itemID {
			grab.AlternateID = hash
		}
	}
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := identity.locked.Accepted(recordCtx, grab); err != nil {
		identity.locked.UncertainGrab(offer.Media, hashes)
		return "", nil, errAutomaticStorage
	}
	return itemID, nil, nil
}

func unacknowledged(reasons, acknowledged []string) bool {
	return slices.ContainsFunc(reasons, func(reason string) bool { return !slices.Contains(acknowledged, reason) })
}

func correctedMedia(catalog *Catalog, target Target, media activity.Media) (activity.Media, bool) {
	if target.MovieID > 0 {
		return media, media.MovieID == target.MovieID && media.SeriesID == 0 && len(media.EpisodeIDs) == 0
	}
	if media.MovieID != 0 || len(media.EpisodeIDs) == 0 {
		return activity.Media{}, false
	}
	if target.EpisodeID > 0 {
		if len(media.EpisodeIDs) != 1 || media.EpisodeIDs[0] != target.EpisodeID {
			return activity.Media{}, false
		}
		episode := catalog.Episode(target.EpisodeID)
		if episode == nil || media.SeriesID != 0 && media.SeriesID != episode.SeriesID {
			return activity.Media{}, false
		}
		return activity.Media{SeriesID: episode.SeriesID, EpisodeIDs: media.EpisodeIDs}, true
	}
	if target.Season == nil || media.SeriesID != 0 && media.SeriesID != target.SeriesID {
		return activity.Media{}, false
	}
	seen := make(map[int32]bool, len(media.EpisodeIDs))
	for _, id := range media.EpisodeIDs {
		episode := catalog.Episode(id)
		if episode == nil || episode.SeriesID != target.SeriesID || seen[id] {
			return activity.Media{}, false
		}
		seen[id] = true
	}
	return activity.Media{SeriesID: target.SeriesID, EpisodeIDs: media.EpisodeIDs}, true
}
