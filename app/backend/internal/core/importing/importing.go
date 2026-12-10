// Package importing inspects completed torrents and publishes matched media in the library.
package importing

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/profiles"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
)

// Service imports completed downloads from one trusted root.
type Service struct {
	pool         *pgxpool.Pool
	catalog      *library.Library
	tracker      *activity.Store
	queue        *downloadclients.Queue
	profiles     *profiles.Store
	worker       *transcoding.Worker
	preparer     *transcoding.Preparer
	downloadRoot string
	requests     chan request
}

type itemWork struct {
	clientID int32
	session  uuid.UUID
	item     downloadclients.Item
}
type request struct {
	work     itemWork
	retryID  int32
	accepted chan bool
}

// New binds the import loop to the same gates and preparation worker as the running service.
func New(root string, pool *pgxpool.Pool, catalog *library.Library, tracker *activity.Store, queue *downloadclients.Queue, profiles *profiles.Store, worker *transcoding.Worker, preparer *transcoding.Preparer) *Service {
	return &Service{pool: pool, catalog: catalog, tracker: tracker, queue: queue, profiles: profiles, worker: worker, preparer: preparer, downloadRoot: root, requests: make(chan request)}
}

func (s *Service) withLive(ctx context.Context, w itemWork, fn func(*activity.Locked) error) error {
	return s.tracker.WithClient(ctx, w.clientID, func(locked *activity.Locked) error {
		if _, session, ok := s.queue.Session(w.clientID); !ok || session != w.session || !locked.Ready(session) {
			return activity.ErrConflict
		}
		return fn(locked)
	})
}
