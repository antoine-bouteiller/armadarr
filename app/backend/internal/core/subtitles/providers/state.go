package providers

import (
	"context"
	"strconv"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

type accountState struct {
	gate chan struct{} // serializes logical calls and configuration changes for an account

	// Guarded by Providers.mu; writes to deadlines also hold the account gate.
	refs       int
	known      bool
	backoff    time.Time
	quotaUntil time.Time

	session  Session
	settings string
	sealed   string
	pace     pacing
	failures int
}

func (s *accountState) fillDeadlines(config *Config, now time.Time) {
	if config.Enabled && s.backoff.After(now) {
		config.BackoffUntil = s.backoff
	}
	if s.quotaUntil.After(now) {
		config.QuotaUntil = s.quotaUntil
	}
}

func (p *Providers) lock(ctx context.Context, id int32) (*accountState, error) {
	p.mu.Lock()
	state := p.states[id]
	if state == nil {
		state = &accountState{gate: make(chan struct{}, 1)}
		p.states[id] = state
	}
	state.refs++
	p.mu.Unlock()
	select {
	case state.gate <- struct{}{}:
		if err := ctx.Err(); err != nil {
			p.unlock(id, state)
			return nil, err
		}
		return state, nil
	case <-ctx.Done():
		p.release(id, state)
		return nil, ctx.Err()
	}
}

func (p *Providers) unlock(id int32, state *accountState) {
	<-state.gate
	p.release(id, state)
}

func (p *Providers) release(id int32, state *accountState) {
	p.mu.Lock()
	defer p.mu.Unlock()
	state.refs--
	if state.refs == 0 && !state.known {
		delete(p.states, id)
	}
}

func (p *Providers) setKnown(state *accountState, known bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	state.known = known
}

func (p *Providers) failHealth(ctx context.Context, config Config, state *accountState, failure *Error) error {
	state.failures = min(state.failures+1, 8)
	backoff := min(5*time.Minute<<uint(state.failures-1), 6*time.Hour)
	p.mu.Lock()
	state.backoff = p.now().Add(max(backoff, failure.RetryAfter))
	p.mu.Unlock()
	if state.failures < 2 {
		return nil
	}
	return p.reconcile(ctx, config, "subtitle_provider_failing", failure.Failure)
}

func (p *Providers) clearHealth(ctx context.Context, config Config, state *accountState) error {
	state.failures = 0
	p.mu.Lock()
	state.backoff = time.Time{}
	p.mu.Unlock()
	return p.reconcile(ctx, config, "", "")
}

func (p *Providers) reconcile(ctx context.Context, config Config, reason tasks.IssueReason, failure Failure) error {
	id := strconv.FormatInt(int64(config.ID), 10)
	var issues []tasks.Issue
	if reason != "" {
		issues = []tasks.Issue{{Subject: id, Reason: reason, Params: map[string]string{"name": config.Name, "failure": string(failure)}}}
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	return storageError(writeCtx, "reconcile account health", p.issues.Reconcile(writeCtx, "provider/"+id, issues))
}
