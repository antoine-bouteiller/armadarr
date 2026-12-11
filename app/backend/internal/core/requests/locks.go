package requests

import (
	"context"
	"sync"
)

// Armadarr runs as one process, so title mutations only need an in-process lock.
type titleLocks struct {
	mu      sync.Mutex
	entries map[TitleKey]*titleLock
}

type titleLock struct {
	held chan struct{}
	refs int
}

func (l *titleLocks) acquire(ctx context.Context, key TitleKey) (func(), error) {
	l.mu.Lock()
	if l.entries == nil {
		l.entries = make(map[TitleKey]*titleLock)
	}
	entry := l.entries[key]
	if entry == nil {
		entry = &titleLock{held: make(chan struct{}, 1)}
		l.entries[key] = entry
	}
	entry.refs++
	l.mu.Unlock()

	release := func() {
		l.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(l.entries, key)
		}
		l.mu.Unlock()
	}
	unlock := func() {
		<-entry.held
		release()
	}
	select {
	case entry.held <- struct{}{}:
		if err := ctx.Err(); err != nil {
			unlock()
			return nil, err
		}
		return unlock, nil
	case <-ctx.Done():
		release()
		return nil, ctx.Err()
	}
}
