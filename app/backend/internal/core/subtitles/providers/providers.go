// Package providers manages subtitle accounts and ranks and downloads their candidates.
package providers

import (
	"cmp"
	"context"
	"errors"
	"slices"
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

// List returns saved accounts in driver priority order with their active deadlines.
func (p *Providers) List(ctx context.Context) ([]Config, error) {
	accounts, err := p.store.list(ctx)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(accounts, func(a, b Config) int { return cmp.Compare(driverPriority(a.Kind), driverPriority(b.Kind)) })
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	for i := range accounts {
		if state := p.states[accounts[i].ID]; state != nil {
			state.fillDeadlines(&accounts[i], now)
		}
	}
	return accounts, nil
}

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
		if err := p.clearHealth(ctx, config, state); err != nil {
			return config, err
		}
	}
	p.mu.Lock()
	state.fillDeadlines(&config, p.now())
	p.mu.Unlock()
	return config, nil
}
