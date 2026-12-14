package main

import (
	"context"
	"log/slog"
	"sync"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

type approvalSearchQueue struct {
	mu      sync.Mutex
	pending []grabbing.ApprovedTitle
	wake    chan struct{}
}

func (q *approvalSearchQueue) enqueue(kind library.MediaKind, libraryID int32, seasons []int32) {
	q.mu.Lock()
	q.pending = append(q.pending, grabbing.ApprovedTitle{Kind: kind, LibraryID: libraryID, Seasons: seasons})
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *approvalSearchQueue) run(ctx context.Context, grabber *grabbing.Domain) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-q.wake:
		}
		q.mu.Lock()
		pending := q.pending
		q.pending = nil
		q.mu.Unlock()
		for _, title := range pending {
			if ctx.Err() != nil {
				return
			}
			if err := grabber.SearchApproved(ctx, title); err != nil && ctx.Err() == nil {
				slog.ErrorContext(ctx, "approval search failed", "kind", title.Kind, "library_id", title.LibraryID, "seasons", title.Seasons, "error", err)
			}
		}
	}
}
