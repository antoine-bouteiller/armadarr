package downloadclients

import (
	"context"

	"github.com/google/uuid"
)

// AddIdentifiedToSession adds only on the checked generation and returns the driver's queue key when available.
func (q *Queue) AddIdentifiedToSession(ctx context.Context, clientID int32, expected uuid.UUID, addition Addition) (string, error) {
	if !validAddition(addition) {
		return "", ErrInvalidAddition
	}
	q.mu.Lock()
	if !q.currentSession(clientID, expected) {
		q.mu.Unlock()
		return "", ErrSessionChanged
	}
	session := q.clients[clientID].session
	q.mu.Unlock()
	if driver, ok := session.(interface {
		AddIdentified(context.Context, Addition) (string, error)
	}); ok {
		return driver.AddIdentified(ctx, addition)
	}
	return "", session.Add(ctx, addition)
}
