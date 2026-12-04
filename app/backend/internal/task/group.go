package task

import (
	"context"
	"sync"
)

type entry struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// Group runs at most one task per key. A task must not call Start or Stop on its own group.
type Group[K comparable] struct {
	ctx     context.Context
	mu      sync.Mutex
	entries map[K]entry
	wg      sync.WaitGroup
}

// NewGroup returns a Group whose tasks stop when ctx is done.
func NewGroup[K comparable](ctx context.Context) *Group[K] {
	return &Group[K]{ctx: ctx, entries: map[K]entry{}}
}

// Start stops the task running under key, then starts task.
func (g *Group[K]) Start(key K, task Task) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.stop(key)
	if g.ctx.Err() != nil {
		return
	}
	ctx, cancel := context.WithCancel(g.ctx)
	e := entry{cancel: cancel, done: make(chan struct{})}
	g.entries[key] = e
	g.wg.Go(func() {
		defer close(e.done)
		defer cancel()
		Run(ctx, task)
	})
}

// Stop cancels the task running under key and waits for it to return.
func (g *Group[K]) Stop(key K) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.stop(key)
}

// Wait returns once the group context is done and every task has returned.
func (g *Group[K]) Wait() {
	<-g.ctx.Done()
	// A Start that saw the context alive has registered its task once it releases the lock.
	g.mu.Lock()
	g.mu.Unlock() //nolint:staticcheck // the empty critical section is the barrier
	g.wg.Wait()
}

func (g *Group[K]) stop(key K) {
	entry, ok := g.entries[key]
	if !ok {
		return
	}
	delete(g.entries, key)
	entry.cancel()
	<-entry.done
}
