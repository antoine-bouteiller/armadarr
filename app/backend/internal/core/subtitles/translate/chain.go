// Package translate translates subtitle cue text through configured engines.
package translate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
)

// ErrNoEngines means every translation provider is disabled.
var ErrNoEngines = errors.New("no translation engines configured")

var errUnavailable = errors.New("translation client is unavailable")

// Engine translates cue text in source order.
type Engine interface {
	Translate(ctx context.Context, from, to string, texts []string) ([]string, error)
}

// Kind identifies a built-in translation provider.
type Kind string

// The built-in translation providers.
const (
	Gemini          Kind = "gemini"
	GoogleTranslate Kind = "google_translate"
)

type builtin struct {
	kind    Kind
	name    string
	enabled bool
	ready   bool // has the credentials it needs
	run     func(ctx context.Context, client *http.Client, from, to string, texts []string) ([]string, error)
}

// builtins lists every provider in the order a run tries them. One list shares its request pacing.
func builtins(cfg settings.TranslationConfig) []builtin {
	pace := &pacer{}
	return []builtin{
		{
			kind: Gemini, name: "Gemini", enabled: cfg.Gemini.Enabled, ready: cfg.Gemini.Ready(),
			run: func(ctx context.Context, client *http.Client, from, to string, texts []string) ([]string, error) {
				return gemini(ctx, client, pace, cfg.Gemini.APIKey, cfg.Gemini.Model, from, to, texts)
			},
		},
		{kind: GoogleTranslate, name: "Google Translate", enabled: cfg.GoogleTranslate.Enabled, ready: true, run: googleWeb},
	}
}

type backend struct {
	builtin
	limited bool
}

// Chain belongs to one translation run. It remembers which providers hit a limit.
type Chain struct {
	client   *http.Client
	backends []backend
}

func newChain(providers []builtin, client *http.Client) (*Chain, error) {
	chain := &Chain{}
	for _, provider := range providers {
		if provider.enabled {
			chain.backends = append(chain.backends, backend{builtin: provider})
		}
	}
	if len(chain.backends) == 0 {
		return nil, ErrNoEngines
	}
	if client == nil {
		return nil, errUnavailable
	}
	chain.client = boundedClient(client)
	return chain, nil
}

// boundedClient copies client, adding a default timeout and refusing redirects.
func boundedClient(client *http.Client) *http.Client {
	bounded := *client
	if bounded.Timeout <= 0 {
		bounded.Timeout = 30 * time.Second
	}
	bounded.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &bounded
}

// Translate returns a complete result from one provider or no result.
func (c *Chain) Translate(ctx context.Context, source, target string, texts []string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(texts) == 0 {
		return nil, nil
	}
	for i := range c.backends {
		entry := &c.backends[i]
		if entry.limited {
			continue
		}
		translated, err := entry.run(ctx, c.client, source, target, texts)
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
