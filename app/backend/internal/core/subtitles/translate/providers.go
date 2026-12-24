package translate

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/translate/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

const (
	writeTimeout = 5 * time.Second
	retention    = 90 * 24 * time.Hour
)

var (
	// ErrInvalid is returned for an unknown provider or a setting it does not have.
	ErrInvalid = errors.New("invalid translation provider configuration")
	// ErrPrecondition is returned when enabling or testing Gemini without an API key and a model.
	ErrPrecondition = settings.ErrTranslationCredentials
)

// Provider is the operator view of a built-in provider, without its API key.
type Provider struct {
	Kind         Kind
	Name         string
	Enabled      bool
	Model        string
	HasAPIKey    bool
	BackoffUntil time.Time
}

// Change replaces only supplied fields. Clearing the API key also disables the provider.
type Change struct {
	Enabled     *bool
	Model       *string
	APIKey      *string
	ClearAPIKey bool
}

// Outcome reports a provider test. An empty failure means success.
type Outcome struct {
	Failure Failure
	Elapsed time.Duration
}

// Stats summarizes a provider's recorded calls in the requested period.
type Stats struct {
	Kind                   Kind
	Translations, Failures int64
	MeanResponse           time.Duration
}

type health struct {
	failures int
	backoff  time.Time
}

// Providers configures the built-in translation providers and owns their health.
type Providers struct {
	store   *settings.TranslationStore
	queries *sqlc.Queries
	client  *http.Client
	issues  *tasks.Reporter
	now     func() time.Time

	mu     sync.Mutex // serializes configuration and health changes, never held during a provider call
	health map[Kind]health
}

// NewProviders builds the translation providers without contacting them.
// A nil client leaves enabled providers unavailable, not disabled.
func NewProviders(pool *pgxpool.Pool, store *settings.TranslationStore, client *http.Client) *Providers {
	return &Providers{
		store: store, queries: sqlc.New(pool), client: client, now: time.Now, health: make(map[Kind]health),
		issues: tasks.NewStore(pool).Reporter("subtitles.translation"),
	}
}

// List returns every provider in the order a run tries them.
func (p *Providers) List(ctx context.Context) ([]Provider, error) {
	cfg, err := p.store.Load(ctx)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.view(cfg), nil
}

func (p *Providers) view(cfg settings.TranslationConfig) []Provider {
	var views []Provider
	for _, provider := range builtins(cfg) {
		view := Provider{Kind: provider.kind, Name: provider.name, Enabled: provider.enabled}
		if provider.kind == Gemini {
			view.Model, view.HasAPIKey = cfg.Gemini.Model, cfg.Gemini.APIKey != ""
		}
		if backoff := p.health[provider.kind].backoff; backoff.After(p.now()) {
			view.BackoffUntil = backoff
		}
		views = append(views, view)
	}
	return views
}

// Update changes only the supplied fields of one provider.
func (p *Providers) Update(ctx context.Context, kind Kind, change Change) (Provider, error) {
	var update settings.TranslationUpdate
	switch kind {
	case Gemini:
		update = settings.TranslationUpdate{
			GeminiEnabled: change.Enabled, GeminiModel: change.Model, GeminiAPIKey: change.APIKey, ClearGeminiKey: change.ClearAPIKey,
		}
	case GoogleTranslate:
		if change.Model != nil || change.APIKey != nil || change.ClearAPIKey {
			return Provider{}, ErrInvalid
		}
		update.GoogleTranslate = change.Enabled
	default:
		return Provider{}, ErrInvalid
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	cfg, err := p.store.Update(ctx, update)
	if errors.Is(err, settings.ErrInvalidTranslationSettings) {
		return Provider{}, ErrInvalid
	}
	if err != nil {
		return Provider{}, err
	}
	provider, _ := find(cfg, kind)
	if !provider.enabled {
		if err := p.settle(ctx, provider, nil); err != nil {
			return Provider{}, err
		}
	}
	for _, view := range p.view(cfg) {
		if view.Kind == kind {
			return view, nil
		}
	}
	return Provider{}, ErrInvalid
}

// Test translates a short sample with the saved settings, even when the provider is disabled or in backoff.
func (p *Providers) Test(ctx context.Context, kind Kind) (Outcome, error) {
	cfg, err := p.store.Load(ctx)
	if err != nil {
		return Outcome{}, err
	}
	provider, ok := find(cfg, kind)
	if !ok {
		return Outcome{}, ErrInvalid
	}
	if !provider.ready {
		return Outcome{}, ErrPrecondition
	}
	if p.client == nil {
		return Outcome{}, errUnavailable
	}
	sample := []string{"Bonjour"}
	_, outcome, err := p.call(ctx, provider, sqlc.TranslationProviderCallKindTest, boundedClient(p.client, provider.timeout), "fr", "en", sample)
	if ctx.Err() != nil {
		return Outcome{}, ctx.Err()
	}
	if outcome.Failure != "" {
		err = nil
	}
	return outcome, err
}

// Chain snapshots the enabled providers for one run. Its calls are recorded, and it skips a
// provider in backoff at the start of the run as if it were limited.
func (p *Providers) Chain(ctx context.Context) (*Chain, error) {
	cfg, err := p.store.Load(ctx)
	if err != nil {
		return nil, err
	}
	providers := builtins(cfg)
	for i, provider := range providers {
		skip := p.backedOff(provider.kind)
		providers[i].run = func(ctx context.Context, client *http.Client, from, to string, texts []string) ([]string, error) {
			if skip {
				return nil, ErrLimit
			}
			translated, _, err := p.call(ctx, provider, sqlc.TranslationProviderCallKindTranslation, client, from, to, texts)
			return translated, err
		}
	}
	return newChain(providers, p.client)
}

// Stats includes providers without calls. Only successful calls affect the mean.
func (p *Providers) Stats(ctx context.Context, since time.Time) ([]Stats, error) {
	now := p.now()
	rows, err := p.queries.ProviderStats(ctx, sqlc.ProviderStatsParams{Since: since, Cutoff: now.Add(-retention), AsOf: now})
	if err != nil {
		return nil, err
	}
	var stats []Stats
	for _, provider := range builtins(settings.TranslationConfig{}) {
		stat := Stats{Kind: provider.kind}
		for _, row := range rows {
			if Kind(row.Provider) == provider.kind {
				stat.Translations, stat.Failures = row.Translations, row.Failures
				stat.MeanResponse = time.Duration(math.Round(row.MeanMs * float64(time.Millisecond)))
			}
		}
		stats = append(stats, stat)
	}
	return stats, nil
}

// Prune removes only call records older than 90 days. The daily job calls it.
func (p *Providers) Prune(ctx context.Context) error {
	return p.queries.PruneCalls(ctx, p.now().Add(-retention))
}

func find(cfg settings.TranslationConfig, kind Kind) (builtin, bool) {
	for _, provider := range builtins(cfg) {
		if provider.kind == kind {
			return provider, true
		}
	}
	return builtin{}, false
}

func (p *Providers) backedOff(kind Kind) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.health[kind].backoff.After(p.now())
}

// call runs one logical translation, records it and updates the provider's health. A canceled
// call and one that sent no request leave no trace.
func (p *Providers) call(ctx context.Context, provider builtin, kind sqlc.TranslationProviderCallKind, client *http.Client, from, to string, texts []string) ([]string, Outcome, error) {
	occurred, started := p.now(), time.Now()
	translated, err := provider.run(ctx, client, from, to, texts)
	outcome := Outcome{Elapsed: time.Since(started)}
	if ctx.Err() != nil || errors.Is(err, errOversize) {
		return nil, outcome, err
	}
	var failure *callError
	if err != nil && !errors.As(err, &failure) {
		failure = &callError{failure: InvalidResponse, err: err}
	}
	if failure != nil {
		outcome.Failure = failure.failure
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	// A paid translation is worth keeping even if its bookkeeping fails.
	if recordErr := p.queries.RecordCall(writeCtx, sqlc.RecordCallParams{
		Provider: sqlc.TranslationProviderKind(provider.kind), OccurredAt: occurred, Kind: kind,
		Failure: string(outcome.Failure), ElapsedMs: int32(min(outcome.Elapsed.Milliseconds(), math.MaxInt32)), //nolint:gosec // Bounded above.
	}); recordErr != nil {
		slog.WarnContext(ctx, "record translation call", "provider", provider.kind, "error", recordErr)
	}
	if failure == nil || !failure.content {
		if healthErr := p.updateHealth(writeCtx, provider.kind, failure); healthErr != nil {
			slog.WarnContext(ctx, "update translation provider health", "provider", provider.kind, "error", healthErr)
		}
	}
	return translated, outcome, err
}

// updateHealth ignores a provider that was disabled while the call was in flight.
func (p *Providers) updateHealth(ctx context.Context, kind Kind, failure *callError) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	cfg, err := p.store.Load(ctx)
	if err != nil {
		return err
	}
	provider, _ := find(cfg, kind)
	if !provider.enabled {
		return nil
	}
	return p.settle(ctx, provider, failure)
}

// settle applies an outcome under p.mu. No failure clears the backoff and the issue. The second
// consecutive failure opens one.
func (p *Providers) settle(ctx context.Context, provider builtin, failure *callError) error {
	var issues []tasks.Issue
	if failure == nil {
		delete(p.health, provider.kind)
	} else {
		state := p.health[provider.kind]
		state.failures = min(state.failures+1, 8)
		backoff := min(5*time.Minute<<uint(state.failures-1), 6*time.Hour)
		state.backoff = p.now().Add(max(backoff, failure.retryAfter))
		p.health[provider.kind] = state
		if state.failures < 2 {
			return nil
		}
		issues = []tasks.Issue{{
			Subject: string(provider.kind), Reason: "subtitle_provider_failing",
			Params: map[string]string{"name": provider.name, "failure": string(failure.failure)},
		}}
	}
	return p.issues.Reconcile(ctx, "provider/"+string(provider.kind), issues)
}
