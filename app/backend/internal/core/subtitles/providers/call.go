package providers

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/providers/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/gestdown"
)

type callKind string

const (
	automaticSearch   callKind = "automatic_search"
	interactiveSearch callKind = "interactive_search"
	downloadCall      callKind = "download"
	testCall          callKind = "test"

	callTimeout  = time.Minute
	writeTimeout = 5 * time.Second

	// MaxSubtitleBytes bounds both the raw response body and its decoded UTF-8 bytes.
	MaxSubtitleBytes = 2 << 20
)

// Outcome reports a saved account test without returning any upstream diagnostic or credentials.
type Outcome struct {
	ProviderID int32
	Attempted  bool
	Failure    Failure
	Elapsed    time.Duration
}

type callRequest struct {
	kind      callKind
	query     Query
	candidate Candidate
}

type callResult struct {
	Outcome
	config     Config
	candidates []Candidate
	srt        []byte
}

// Test checks the saved account even when disabled or backed off. Provider failures are outcomes.
func (p *Providers) Test(ctx context.Context, id int32) (Outcome, error) {
	result, err := p.call(ctx, id, callRequest{kind: testCall})
	var failure *Error
	if errors.As(err, &failure) {
		err = nil
	}
	return result.Outcome, err
}

// Download uses the account and locator carried by the candidate. A disabled, removed or
// blocklisted selection (or a quota skip) returns attempted=false. It never writes a verdict.
func (p *Providers) Download(ctx context.Context, candidate Candidate) (srt []byte, attempted bool, err error) {
	result, err := p.call(ctx, candidate.ProviderID, callRequest{kind: downloadCall, candidate: candidate})
	return result.srt, result.Attempted, err
}

func searchEligible(config Config, driver Driver, query Query) bool {
	if !config.Enabled || query.Language == "" || (query.MediaKind != Movie && query.MediaKind != Episode) {
		return false
	}
	if driver != nil && !slices.Contains(driver.MediaKinds(), query.MediaKind) {
		return false
	}
	switch config.Kind {
	case OpenSubtitlesCom:
		return openSubtitlesQuery(query).Searchable()
	case Gestdown:
		return query.MediaKind == Episode && query.TVDBID > 0 && !query.Forced && gestdown.SupportsLanguage(query.Language)
	default:
		return false
	}
}

func (p *Providers) call(ctx context.Context, id int32, req callRequest) (callResult, error) {
	result := callResult{Outcome: Outcome{ProviderID: id}}
	state, err := p.lock(ctx, id)
	if err != nil {
		return result, err
	}
	defer p.unlock(id, state)
	saved, err := p.store.get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		p.setKnown(state, false)
		if req.kind != testCall {
			return result, nil
		}
	}
	if err != nil {
		return result, err
	}
	p.setKnown(state, true)
	result.config = saved.Config
	driver := p.drivers[saved.Kind]
	if req.kind != testCall && p.now().Before(state.quotaUntil) {
		return result, nil
	}
	switch req.kind {
	case automaticSearch, interactiveSearch:
		if !searchEligible(saved.Config, driver, req.query) || (req.kind == automaticSearch && p.now().Before(state.backoff)) {
			return result, nil
		}
		if !saved.Settings.UseHash {
			req.query.MovieHash = ""
		}
	case testCall:
		if saved.Kind == OpenSubtitlesCom && !saved.HasCredentials {
			return result, ErrPrecondition
		}
	case downloadCall:
		if !saved.Enabled || req.candidate.Kind != saved.Kind || req.candidate.ID == "" {
			return result, nil
		}
		blocked, err := p.store.blocked(ctx, req.candidate)
		if err != nil || blocked {
			return result, err
		}
	}

	session := p.open(saved, state, driver)
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if session == nil {
		result.Failure = InvalidResponse
		if saved.Enabled {
			if err := p.reconcile(ctx, saved.Config, "subtitle_provider_misconfigured", result.Failure); err != nil {
				return result, err
			}
		}
		return result, &Error{Failure: result.Failure}
	}
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	trace := &callTrace{clock: p.now, account: saved.Kind, kind: req.kind}
	err = req.run(context.WithValue(callCtx, traceKey{}, trace), session, &result)
	if callCtx.Err() != nil {
		err = &Error{Failure: Unreachable}
	}
	cancel()
	started, elapsed, attempted := trace.attempt.timing()
	result.Attempted, result.Elapsed = attempted, elapsed
	failure := safeFailure(err)
	auth, quotaUntil := trace.snapshot()
	if failure != nil && failure.Failure == QuotaExceeded {
		if saved.Kind != OpenSubtitlesCom || req.kind != downloadCall {
			failure = &Error{Failure: InvalidResponse}
		} else if quotaUntil.Before(failure.QuotaReset) {
			quotaUntil = failure.QuotaReset
		}
	}
	var count *int
	if failure != nil {
		result.Failure = failure.Failure
		result.candidates, result.srt = nil, nil
	} else if req.kind == automaticSearch || req.kind == interactiveSearch {
		count = new(len(result.candidates))
	}
	if attempted {
		if state.quotaUntil.Before(quotaUntil) {
			p.mu.Lock()
			state.quotaUntil = quotaUntil
			p.mu.Unlock()
		}
		recordErr := p.record(ctx, saved.ID, auth, callRecord{
			kind: req.kind, started: started, elapsed: elapsed, failure: result.Failure, count: count,
			query: req.searchLabel(),
		})
		if saved.Enabled && ctx.Err() == nil && result.Failure != QuotaExceeded && !payloadFailure(req.kind, err) {
			var healthErr error
			if failure == nil {
				healthErr = p.clearHealth(ctx, saved.Config, state)
			} else {
				healthErr = p.failHealth(ctx, saved.Config, state, failure)
			}
			if healthErr != nil {
				return result, healthErr
			}
		}
		if recordErr != nil {
			return result, recordErr
		}
	} else if req.kind == downloadCall {
		result.srt = nil
	}
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if failure != nil {
		return result, failure
	}
	return result, nil
}

func (p *Providers) open(saved account, state *accountState, driver Driver) Session {
	var sealed string
	if saved.sealed != nil {
		sealed = *saved.sealed
	}
	if state.session != nil && saved.rawSettings == state.settings && sealed == state.sealed {
		return state.session
	}
	state.session = nil
	if driver == nil {
		return nil
	}
	if _, valid := decodeSettings(saved.Kind, saved.rawSettings); !valid {
		return nil
	}
	client := p.client(saved.Kind, state, driver.MinInterval())
	if client == nil {
		return nil
	}
	var rawSecrets json.RawMessage
	if saved.sealed != nil {
		if saved.Kind != OpenSubtitlesCom || p.store.cipher == nil {
			return nil
		}
		opened, err := p.store.cipher.Open(sealed, secretsAAD(saved.ID))
		if err != nil {
			return nil
		}
		rawSecrets = opened
	}
	session, err := driver.Open(json.RawMessage(saved.rawSettings), rawSecrets, client)
	if err != nil {
		return nil
	}
	state.session, state.settings, state.sealed = session, saved.rawSettings, sealed
	return session
}

func (r callRequest) run(ctx context.Context, session Session, result *callResult) (err error) {
	switch r.kind {
	case automaticSearch, interactiveSearch:
		candidates, err := session.Search(ctx, r.query)
		result.candidates = make([]Candidate, 0, len(candidates))
		for _, candidate := range candidates {
			candidate.ProviderID, candidate.Kind = result.ProviderID, result.config.Kind
			candidate.HashMatch = r.query.MovieHash != "" && candidate.HashMatch
			result.candidates = append(result.candidates, candidate)
		}
		return err
	case downloadCall:
		result.srt, err = session.Download(ctx, r.candidate)
		if err == nil && !validPayload(result.srt) {
			return &PayloadError{}
		}
		return err
	case testCall:
		return session.Test(ctx)
	}
	return nil
}

func validPayload(srt []byte) bool {
	if len(srt) == 0 || len(srt) > MaxSubtitleBytes || !utf8.Valid(srt) {
		return false
	}
	cues, err := transcoding.ParseSRT(srt)
	return err == nil && len(cues) > 0
}

func payloadFailure(kind callKind, err error) bool {
	var payload *PayloadError
	return kind == downloadCall && errors.As(err, &payload)
}

func (s *Store) blocked(ctx context.Context, candidate Candidate) (bool, error) {
	blocked, err := s.queries.SubtitleBlocked(ctx, sqlc.SubtitleBlockedParams{
		Provider: sqlc.SubtitleProviderKind(candidate.Kind), ProviderSubtitleID: candidate.ID,
	})
	return blocked, storageError(ctx, "recheck subtitle blocklist", err)
}
