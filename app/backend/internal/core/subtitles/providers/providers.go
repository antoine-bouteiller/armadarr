// Package providers manages subtitle accounts and ranks and downloads their candidates.
package providers

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

// Providers runs the registered drivers and owns each account's in-memory state.
type Providers struct {
	store   *Store
	drivers map[Kind]Driver
	clients Clients
	issues  *tasks.Reporter
	now     func() time.Time

	mu     sync.Mutex
	states map[int32]*accountState
}

// New registers the supplied drivers and clients. It neither seeds nor contacts providers.
func New(store *Store, drivers []Driver, clients Clients) *Providers {
	byKind := make(map[Kind]Driver, len(drivers))
	for _, driver := range drivers {
		byKind[driver.Kind()] = driver
	}
	return &Providers{
		store: store, drivers: byKind, clients: clients, now: time.Now, states: make(map[int32]*accountState),
		issues: tasks.NewStore(store.pool).Reporter("subtitles.providers"),
	}
}

// Create saves a new account. It is disabled unless explicitly enabled.
func (p *Providers) Create(ctx context.Context, kind Kind, change Change) (Config, error) {
	return p.store.create(ctx, kind, change)
}

// List returns saved accounts ordered by priority, then account ID.
func (p *Providers) List(ctx context.Context) ([]Config, error) { return p.store.list(ctx) }

// Update changes only supplied configuration fields.
func (p *Providers) Update(ctx context.Context, id int32, change Change) (Config, error) {
	state, err := p.lock(ctx, id)
	if err != nil {
		return Config{}, err
	}
	defer p.unlock(id, state)
	config, err := p.store.update(ctx, id, change)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			p.setKnown(state, false)
		}
		return Config{}, err
	}
	p.setKnown(state, true)
	if !config.Enabled {
		state.session = nil
		return config, p.clearHealth(ctx, config, state)
	}
	return config, nil
}

// Delete removes the account and its call history, without touching driver-wide blocklist entries.
func (p *Providers) Delete(ctx context.Context, id int32) error {
	state, err := p.lock(ctx, id)
	if err != nil {
		return err
	}
	defer p.unlock(id, state)
	if err := p.store.delete(ctx, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			p.setKnown(state, false)
		}
		return err
	}
	p.setKnown(state, false)
	state.session = nil
	return p.clearHealth(ctx, Config{ID: id}, state)
}
