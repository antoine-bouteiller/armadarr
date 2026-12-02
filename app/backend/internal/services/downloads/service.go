// Package downloads serves download client settings and the live download queue.
package downloads

import (
	"sync"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

// Service handles both the download client and queue RPCs.
type Service struct {
	store   *downloadclients.Store
	queue   *downloadclients.Queue
	drivers map[downloadclients.Kind]downloadclients.Driver

	// Keep each store mutation and the corresponding queue change in commit order.
	mutations sync.Mutex
}

// New builds the service for a store and its running queue.
func New(store *downloadclients.Store, queue *downloadclients.Queue, drivers []downloadclients.Driver) *Service {
	byKind := make(map[downloadclients.Kind]downloadclients.Driver, len(drivers))
	for _, driver := range drivers {
		byKind[driver.Kind()] = driver
	}
	return &Service{store: store, queue: queue, drivers: byKind}
}

// Register registers both download services on server.
func (s *Service) Register(server *connect.Server) {
	armadarrv1connect.RegisterDownloadClientServiceHandler(server, s)
	armadarrv1connect.RegisterDownloadQueueServiceHandler(server, s)
}
