// Package translate translates subtitle cue text through configured engines.
package translate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
)

var (
	// ErrLimit means all enabled engines are limited for this run.
	ErrLimit = errors.New("translation engine limit reached")
	// ErrNoEngines means translation is disabled.
	ErrNoEngines = errors.New("no translation engines configured")
)

// Engine translates cue text in source order.
type Engine interface {
	Translate(ctx context.Context, from, to string, texts []string) ([]string, error)
}

// Config selects engines and their priority for one run.
type Config struct {
	GoogleWebPriority int
	Gemini            GeminiConfig
}

// GeminiConfig selects a Gemini Developer API model and key.
type GeminiConfig struct {
	Priority int
	APIKey   string
	Model    string
}

type backend struct {
	name     string
	priority int
	run      func(context.Context, *http.Client, string, string, []string) ([]string, error)
	limited  bool
}

// Chain belongs to one translation run. It remembers which engines hit a limit.
type Chain struct {
	client   http.Client
	backends []backend
}

// NewChain orders enabled engines by ascending priority. Priority zero disables an engine.
func NewChain(cfg Config, client *http.Client) (*Chain, error) {
	if err := settings.ValidateTranslationConfig(cfg.GoogleWebPriority, cfg.Gemini.Priority, cfg.Gemini.Model, cfg.Gemini.APIKey); err != nil {
		return nil, err
	}
	chain := &Chain{}
	if client != nil {
		chain.client = *client
	}
	if chain.client.Timeout <= 0 {
		chain.client.Timeout = 30 * time.Second
	}
	chain.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for _, entry := range []backend{
		{name: "Google Translate web", priority: cfg.GoogleWebPriority, run: googleWeb},
		{name: "Gemini", priority: cfg.Gemini.Priority, run: func(ctx context.Context, client *http.Client, from, to string, texts []string) ([]string, error) {
			return gemini(ctx, client, cfg.Gemini.APIKey, cfg.Gemini.Model, from, to, texts)
		}},
	} {
		if entry.priority > 0 {
			chain.backends = append(chain.backends, entry)
		}
	}
	slices.SortFunc(chain.backends, func(a, b backend) int { return a.priority - b.priority })
	return chain, nil
}

// Translate returns a complete result from one engine or no result.
func (c *Chain) Translate(ctx context.Context, source, target string, texts []string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(c.backends) == 0 {
		return nil, ErrNoEngines
	}
	if len(texts) == 0 {
		return nil, nil
	}
	for i := range c.backends {
		entry := &c.backends[i]
		if entry.limited {
			continue
		}
		translated, err := entry.run(ctx, &c.client, source, target, texts)
		if cause := ctx.Err(); cause != nil {
			return nil, cause
		}
		if errors.Is(err, ErrLimit) {
			entry.limited = true
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entry.name, err)
		}
		if !preservesCues(texts, translated) {
			return nil, fmt.Errorf("%s returned invalid cue text", entry.name)
		}
		return translated, nil
	}
	return nil, ErrLimit
}

func preservesCues(source, translated []string) bool {
	if len(source) != len(translated) {
		return false
	}
	for i, cue := range translated {
		if strings.ContainsRune(cue, '\r') || strings.Count(cue, "\n") != strings.Count(source[i], "\n") {
			return false
		}
		for line := range strings.SplitSeq(cue, "\n") {
			if strings.TrimSpace(line) == "" {
				return false
			}
		}
	}
	return true
}
