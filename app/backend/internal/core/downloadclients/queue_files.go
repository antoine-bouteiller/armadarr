package downloadclients

import (
	"context"

	"github.com/google/uuid"
)

// Files lists the files of one item on the session sessionID names. It takes no activity gate and
// may run during a poll. A manifest read across a session replacement is discarded, because it
// describes a client that is no longer the running one.
func (q *Queue) Files(ctx context.Context, clientID int32, sessionID uuid.UUID, itemID string) (Manifest, error) {
	session, err := q.expectedSession(ctx, clientID, sessionID)
	if err != nil {
		return Manifest{}, err
	}
	manifest, err := session.Files(ctx, itemID)
	if err != nil {
		return Manifest{}, err
	}
	q.mu.Lock()
	current := q.currentSession(clientID, sessionID)
	q.mu.Unlock()
	if !current {
		return Manifest{}, ErrSessionChanged
	}
	return manifest, nil
}
