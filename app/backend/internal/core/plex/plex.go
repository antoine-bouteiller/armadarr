// Package plex links one Plex account and synchronizes its selected server and user.
package plex

import (
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	pms "github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/plex"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

// Domain owns the account link and synchronization jobs.
type Domain struct {
	store      *Store
	account    *pms.Client
	httpClient *http.Client
	now        func() time.Time
	mu         sync.Mutex
	pending    *pendingAttempt
}

// New uses account for plex.tv and httpClient for the selected server.
func New(pool *pgxpool.Pool, cipher *secrets.Cipher, account *pms.Client, httpClient *http.Client) *Domain {
	store := &Store{
		pool: pool, cipher: cipher, settings: settings.NewStore(pool),
		issues: tasks.NewStore(pool).Reporter("plex.sync"),
	}
	return &Domain{store: store, account: account, httpClient: httpClient, now: time.Now}
}
