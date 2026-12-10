// Package downloads serves download client settings and the live download queue.
package downloads

import (
	"context"
	"sync"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

// ImportActions accepts operator decisions about an import issue instance.
type ImportActions interface {
	AssignImportFile(ctx context.Context, clientID int32, itemID, file string, issueID int32, movie bool, episodeID int32) error
	RetryImport(ctx context.Context, clientID int32, itemID string, issueID int32) error
}

// Service handles the download client, queue and activity RPCs.
type Service struct {
	store         *downloadclients.Store
	queue         *downloadclients.Queue
	drivers       map[downloadclients.Kind]downloadclients.Driver
	importActions ImportActions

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

// SetImportActions attaches the importer before the activity RPCs are served.
func (s *Service) SetImportActions(actions ImportActions) { s.importActions = actions }

// Register registers both download services on server.
func (s *Service) Register(server *connect.Server) {
	armadarrv1connect.RegisterDownloadClientServiceHandler(server, s)
	armadarrv1connect.RegisterDownloadQueueServiceHandler(server, s)
}
