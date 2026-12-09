package indexers

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

const pruneTaskName tasks.TaskName = "indexers.prune"

// Indexers runs the registered drivers and owns each configured source's live state.
type Indexers struct {
	store   *Store
	drivers map[Kind]Driver
	clients Clients
	issues  *tasks.Reporter

	mu     sync.Mutex // guards states and their backoff deadlines
	states map[int32]*indexerState
}

type indexerState struct {
	gate chan struct{} // serializes calls and configuration changes for this ID

	session    Session
	credential string // retained with the session to scrub public release fields
	nextCall   time.Time
	failures   int

	// Guarded by Indexers.mu; a provisional state for an unknown ID is never retained.
	refs         int
	known        bool
	backoffUntil time.Time
}

// New registers the drivers and the call-history retention job. The caller supplies the HTTP clients.
func New(store *Store, drivers []Driver, clients Clients, issues *tasks.Reporter, manager *tasks.Manager) *Indexers {
	byKind := make(map[Kind]Driver, len(drivers))
	for _, driver := range drivers {
		byKind[driver.Kind()] = driver
	}
	if manager != nil {
		manager.Register(tasks.Job{Name: pruneTaskName, Schedule: "30 5 * * *", Run: func(ctx context.Context, _ *tasks.Report) error {
			return store.Prune(ctx)
		}})
	}
	return &Indexers{store: store, drivers: byKind, clients: clients, issues: issues, states: make(map[int32]*indexerState)}
}

// List returns saved configurations with driver media kinds and current in-memory backoff deadlines.
func (x *Indexers) List(ctx context.Context) ([]Config, error) {
	configs, err := x.store.List(ctx)
	if err != nil {
		return nil, err
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	now := time.Now()
	for i := range configs {
		if driver := x.drivers[configs[i].Kind]; driver != nil {
			configs[i].AdmittedMediaKinds = driver.MediaKinds()
		}
		if state := x.states[configs[i].ID]; configs[i].Enabled && state != nil && state.backoffUntil.After(now) {
			configs[i].BackoffUntil = state.backoffUntil
		}
	}
	return configs, nil
}

// Create creates a disabled Torznab feed.
func (x *Indexers) Create(ctx context.Context, change Change) (Config, error) {
	return x.store.Create(ctx, change)
}

// Update saves a configuration change before invalidating any cached session it affects.
func (x *Indexers) Update(ctx context.Context, id int32, change Change) (Config, error) {
	state, err := x.lock(ctx, id)
	if err != nil {
		return Config{}, err
	}
	defer x.unlock(id, state)
	config, err := x.store.Update(ctx, id, change)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			x.setKnown(state, false)
		}
		return Config{}, err
	}
	x.setKnown(state, true)
	if !config.Enabled || change.Settings != nil || change.Passkey != nil || change.APIKey != nil || change.ClearPasskey || change.ClearAPIKey {
		state.session, state.credential = nil, ""
	}
	if !config.Enabled {
		x.clearHealth(ctx, id, state)
	} else if state.backoffUntil.After(time.Now()) {
		config.BackoffUntil = state.backoffUntil
	}
	return config, nil
}

// Delete removes a Torznab feed and forgets its in-memory state and active issue.
func (x *Indexers) Delete(ctx context.Context, id int32) error {
	state, err := x.lock(ctx, id)
	if err != nil {
		return err
	}
	defer x.unlock(id, state)
	if err := x.store.Delete(ctx, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			x.setKnown(state, false)
		}
		return err
	}
	state.session, state.credential = nil, ""
	x.clearHealth(ctx, id, state)
	x.setKnown(state, false)
	return nil
}

// Stats returns the call history aggregates for the requested period.
func (x *Indexers) Stats(ctx context.Context, since time.Time) ([]Stats, error) {
	return x.store.Stats(ctx, since)
}

func (x *Indexers) lock(ctx context.Context, id int32) (*indexerState, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	x.mu.Lock()
	state := x.states[id]
	if state == nil {
		state = &indexerState{gate: make(chan struct{}, 1)}
		x.states[id] = state
	}
	state.refs++
	x.mu.Unlock()
	select {
	case state.gate <- struct{}{}:
		if err := ctx.Err(); err != nil {
			x.unlock(id, state)
			return nil, err
		}
		return state, nil
	case <-ctx.Done():
		x.release(id, state)
		return nil, ctx.Err()
	}
}

func (x *Indexers) unlock(id int32, state *indexerState) {
	x.release(id, state)
	<-state.gate
}

func (x *Indexers) release(id int32, state *indexerState) {
	x.mu.Lock()
	defer x.mu.Unlock()
	state.refs--
	if state.refs == 0 && !state.known {
		delete(x.states, id)
	}
}

func (x *Indexers) setKnown(state *indexerState, known bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	state.known = known
}

func (x *Indexers) setBackoff(state *indexerState, until time.Time) {
	x.mu.Lock()
	defer x.mu.Unlock()
	state.backoffUntil = until
}
