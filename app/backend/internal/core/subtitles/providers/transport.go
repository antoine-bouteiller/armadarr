package providers

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"
)

type pacing struct {
	mu   sync.Mutex
	next time.Time
}

func (p *pacing) wait(ctx context.Context, interval time.Duration) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		p.mu.Lock()
		now := time.Now()
		delay := p.next.Sub(now)
		if delay <= 0 {
			p.next = now.Add(interval)
			p.mu.Unlock()
			return ctx.Err()
		}
		p.mu.Unlock()
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

type (
	traceKey struct{}
	authKey  struct{}
)

type callTrace struct {
	attempt attemptTiming
	kind    callKind
	account Kind
	clock   func() time.Time

	mu         sync.Mutex
	auth       []callRecord
	quotaUntil time.Time
}

type attemptTiming struct {
	mu      sync.Mutex
	started time.Time
	actual  time.Time
}

func (c *attemptTiming) begin(clock func() time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.actual.IsZero() {
		c.started, c.actual = clock(), time.Now()
	}
}

func (c *attemptTiming) timing() (time.Time, time.Duration, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.actual.IsZero() {
		return time.Time{}, 0, false
	}
	return c.started, time.Since(c.actual), true
}

type pacedTransport struct {
	base     http.RoundTripper
	pacing   *pacing
	interval time.Duration
}

func (t pacedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	trace, ok := ctx.Value(traceKey{}).(*callTrace)
	if !ok {
		return nil, errors.New("provider request has no operation context")
	}
	if err := t.pacing.wait(ctx, t.interval); err != nil {
		return nil, err
	}
	trace.attempt.begin(trace.clock)
	if auth, ok := ctx.Value(authKey{}).(*attemptTiming); ok {
		auth.begin(trace.clock)
	}
	return t.base.RoundTrip(req)
}

func (p *Providers) client(kind Kind, state *accountState, interval time.Duration) *http.Client {
	base := p.clients.Direct
	if kind == Gestdown && p.clients.Solving != nil {
		base = p.clients.Solving
	}
	if base == nil {
		return nil
	}
	client := *base
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	client.Transport = pacedTransport{base: transport, pacing: &state.pace, interval: interval}
	return &client
}
