package indexers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

const (
	automaticSearch   = "automatic_search"
	interactiveSearch = "interactive_search"
	rssCall           = "rss"
	grabCall          = "grab"
	testCall          = "test"

	callTimeout    = time.Minute
	writeTimeout   = 5 * time.Second
	maxTorrentSize = 8 << 20
)

var (
	// ErrStorage indicates a local read failure, not a failure at the indexer.
	ErrStorage = errors.New("could not read indexer configuration")

	errNotEligible = errors.New("indexer is not eligible for this call")
	errBackoff     = errors.New("indexer is in backoff")
)

type request struct {
	kind    string
	tier    Tier
	query   Query
	release Release
}

type reply struct {
	Outcome
	priority int32
	releases []Release
	torrent  Torrent
}

// RSSSource identifies one enabled RSS feed and its priority for deduplication.
type RSSSource struct {
	ID       int32
	Priority int32
}

// RSSSources lists enabled RSS feeds, including sources currently in backoff.
func (x *Indexers) RSSSources(ctx context.Context) ([]RSSSource, error) {
	configs, err := x.store.List(ctx)
	if err != nil {
		return nil, err
	}
	var sources []RSSSource
	for _, config := range configs {
		if rssEligible(config) {
			sources = append(sources, RSSSource{ID: config.ID, Priority: config.Priority})
		}
	}
	return sources, nil
}

func rssEligible(config Config) bool { return config.Enabled && config.RSS && !config.LastResort }

// Recent polls an eligible RSS source outside backoff.
func (x *Indexers) Recent(ctx context.Context, indexerID int32) ([]Release, error) {
	result, err := x.call(ctx, indexerID, request{kind: rssCall})
	return result.releases, err
}

// Fetch returns a known magnet without opening a session, or resolves the release with its driver.
func (x *Indexers) Fetch(ctx context.Context, r Release) (Torrent, error) {
	result, err := x.call(ctx, r.IndexerID, request{kind: grabCall, release: r})
	return result.torrent, err
}

// Test checks a source even when it is disabled or in backoff. Site failures are outcomes.
func (x *Indexers) Test(ctx context.Context, indexerID int32) (Outcome, error) {
	result, err := x.call(ctx, indexerID, request{kind: testCall})
	if result.Failure != "" && ctx.Err() == nil {
		err = nil
	}
	return result.Outcome, err
}

func (x *Indexers) call(ctx context.Context, id int32, req request) (reply, error) {
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	result := reply{Outcome: Outcome{IndexerID: id}}
	state, err := x.lock(callCtx, id)
	if err != nil {
		return callInterrupted(ctx, result)
	}
	defer x.unlock(id, state)

	// Refresh eligibility while holding the gate; the caller's list may predate an update or delete.
	config, err := x.store.Get(callCtx, id)
	if err != nil {
		return x.configReadFailed(ctx, state, req.kind, err)
	}
	x.setKnown(state, true)
	result.priority = config.Priority
	driver := x.drivers[config.Kind]
	switch req.kind {
	case automaticSearch, interactiveSearch:
		if !searchEligible(config, driver, req) {
			return reply{}, errNotEligible
		}
	case rssCall:
		if !rssEligible(config) {
			return reply{}, errNotEligible
		}
	case testCall:
		if config.Kind == YggReborn && !config.HasPasskey {
			return result, fmt.Errorf("%w: YggReborn requires a passkey", ErrPrecondition)
		}
	case grabCall:
		if req.release.Magnet != "" {
			x.record(ctx, id, req, "", "", nil, nil)
			result.torrent = Torrent{Magnet: req.release.Magnet}
			return result, nil
		}
	}
	if (req.kind == automaticSearch || req.kind == rssCall) && state.backoffUntil.After(time.Now()) {
		result.Skipped = true
		return result, errBackoff
	}
	if state.session == nil {
		state.session, state.credential, err = x.open(callCtx, config, driver)
		if err != nil {
			return x.configReadFailed(ctx, state, req.kind, err)
		}
		if state.session == nil {
			if callCtx.Err() != nil {
				return callInterrupted(ctx, result)
			}
			result.Failure = InvalidResponse
			failure := &Error{Failure: result.Failure}
			// Opening a session does no request. Only grabs account for every fetch attempt.
			if req.kind == grabCall {
				x.record(ctx, id, req, "", result.Failure, &result.Elapsed, nil)
			}
			if config.Enabled {
				x.fail(ctx, config, state, failure, "indexer_misconfigured")
			}
			return result, failure
		}
	}
	if err := waitUntil(callCtx, state.nextCall); err != nil {
		return callInterrupted(ctx, result)
	}
	started := time.Now()
	state.nextCall = started.Add(driver.MinInterval())
	err = req.run(callCtx, state.session, &result)
	if callCtx.Err() != nil {
		err = &Error{Failure: Unreachable}
	}
	cancel()
	result.Elapsed = time.Since(started)

	var count *int
	failure := safeFailure(err)
	if failure != nil {
		result.Failure = failure.Failure
		result.releases, result.torrent = nil, Torrent{}
	} else if req.kind == automaticSearch || req.kind == interactiveSearch || req.kind == rssCall {
		n := len(result.releases)
		count = &n
		result.releases = publicReleases(id, result.releases, state.credential)
	}
	x.record(ctx, id, req, state.credential, result.Failure, &result.Elapsed, count)
	if config.Enabled && ctx.Err() == nil {
		if failure == nil {
			x.clearHealth(ctx, id, state)
		} else {
			x.fail(ctx, config, state, failure, "")
		}
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if failure != nil {
		return result, failure
	}
	return result, nil
}

func (req request) run(ctx context.Context, session Session, result *reply) (err error) {
	switch req.kind {
	case automaticSearch, interactiveSearch:
		result.releases, err = session.Search(ctx, req.query)
	case rssCall:
		result.releases, err = session.Recent(ctx)
	case testCall:
		_, err = session.Recent(ctx)
	case grabCall:
		result.torrent, err = session.Fetch(ctx, req.release)
		if err == nil {
			torrent := result.torrent
			if (torrent.Magnet == "") == (len(torrent.File) == 0) || len(torrent.File) > maxTorrentSize {
				return &Error{Failure: InvalidResponse}
			}
		}
	}
	return err
}

// open returns a nil session for an unusable configuration, or an error if storage could not be read.
func (x *Indexers) open(ctx context.Context, config Config, driver Driver) (Session, string, error) {
	if driver == nil {
		return nil, "", nil
	}
	var rawSecrets json.RawMessage
	var credentials storedCredentials
	if config.HasPasskey || config.HasAPIKey {
		var err error
		rawSecrets, err = x.store.OpenSecrets(ctx, config.ID)
		switch {
		case errors.Is(err, secrets.ErrUndecryptable):
			return nil, "", nil
		case err != nil:
			return nil, "", err
		case json.Unmarshal(rawSecrets, &credentials) != nil:
			return nil, "", nil
		}
	}
	client := x.clients.Direct
	if user, ok := driver.(SolverUser); ok && user.UsesSolver(config.Settings) {
		client = x.clients.Solving
	}
	session, err := driver.Open(config.Settings, rawSecrets, client)
	if err != nil {
		return nil, "", nil
	}
	return session, credentials.Passkey + credentials.APIKey, nil // at most one is set per source
}

func (x *Indexers) configReadFailed(ctx context.Context, state *indexerState, kind string, err error) (reply, error) {
	if errors.Is(err, ErrNotFound) {
		x.setKnown(state, false)
	} else if kind == grabCall {
		err = ErrStorage
	}
	if ctx.Err() != nil {
		return reply{}, ctx.Err()
	}
	return reply{}, err
}

// Keep the credential only in the server-side torrent URL. A driver might return it in a
// detail link, tracker URL nested in a magnet, or even in the title.
func publicReleases(id int32, releases []Release, credential string) []Release {
	// Copy before annotating: a session may reuse slices between calls.
	var out []Release
	for _, release := range releases {
		release.IndexerID = id
		if credential != "" {
			release.Title = withoutCredential(release.Title, credential)
			release.InfoHash = withoutCredential(release.InfoHash, credential)
			magnet := withoutCredential(release.Magnet, credential)
			details := withoutCredential(release.DetailsURL, credential)
			if (magnet != release.Magnet || details != release.DetailsURL) && magnet == "" && details == "" && release.TorrentURL == "" {
				continue // no remaining way to resolve this release
			}
			release.Magnet, release.DetailsURL = magnet, details
		}
		out = append(out, release)
	}
	return out
}

func withoutCredential(value, credential string) string {
	if credential != "" {
		if strings.Contains(value, credential) {
			return ""
		}
		// Check both levels of escaping in a tracker URL nested in a magnet.
		decoded := value
		for range 2 {
			unescaped, err := url.QueryUnescape(decoded)
			if err != nil || unescaped == decoded {
				break
			}
			if strings.Contains(unescaped, credential) {
				return ""
			}
			decoded = unescaped
		}
	}
	return value
}

func callInterrupted(ctx context.Context, result reply) (reply, error) {
	if err := ctx.Err(); err != nil {
		return result, err
	}
	result.Failure = Unreachable
	return result, &Error{Failure: Unreachable}
}

func waitUntil(ctx context.Context, at time.Time) error {
	if delay := time.Until(at); delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
		}
	}
	return ctx.Err()
}

// Do not return or log a driver error chain: it can include a credential-bearing URL.
func safeFailure(err error) *Error {
	if err == nil {
		return nil
	}
	var site *Error
	if errors.As(err, &site) && site != nil {
		switch site.Failure {
		case Unreachable, Unauthorized, RateLimited, Blocked, InvalidResponse:
			return &Error{Failure: site.Failure, RetryAfter: site.RetryAfter}
		}
	}
	return &Error{Failure: InvalidResponse}
}

func (x *Indexers) record(ctx context.Context, id int32, req request, credential string, failure Failure, elapsed *time.Duration, count *int) {
	var query string
	if len(req.query.Titles) > 0 {
		query = withoutCredential(req.query.Titles[0], credential)
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	if err := x.store.Record(writeCtx, id, req.kind, query, failure, elapsed, count); err != nil {
		slog.ErrorContext(ctx, "indexer call not recorded", "indexer_id", id, "kind", req.kind)
	}
}

func (x *Indexers) fail(ctx context.Context, config Config, state *indexerState, failure *Error, reason tasks.IssueReason) {
	state.failures = min(state.failures+1, 8)
	backoff := min(5*time.Minute<<uint(state.failures-1), 6*time.Hour)
	x.setBackoff(state, time.Now().Add(max(backoff, failure.RetryAfter)))
	if reason == "" && state.failures >= 2 {
		reason = "indexer_failing"
	}
	if reason != "" {
		x.reconcile(ctx, config.ID, config.Name, reason, failure.Failure)
	}
}

func (x *Indexers) clearHealth(ctx context.Context, id int32, state *indexerState) {
	state.failures = 0
	x.setBackoff(state, time.Time{})
	x.reconcile(ctx, id, "", "", "")
}

func (x *Indexers) reconcile(ctx context.Context, id int32, name string, reason tasks.IssueReason, failure Failure) {
	if x.issues == nil {
		return
	}
	scope := strconv.FormatInt(int64(id), 10)
	var issues []tasks.Issue
	if reason != "" {
		issues = []tasks.Issue{{Subject: name, Reason: reason, Params: map[string]string{"failure": string(failure)}}}
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	if err := x.issues.Reconcile(writeCtx, scope, issues); err != nil {
		slog.ErrorContext(ctx, "indexer issue not reconciled", "indexer_id", id)
	}
}
