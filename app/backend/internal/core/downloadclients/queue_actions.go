package downloadclients

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

var (
	// ErrClientDisabled reports an action on a configured but disabled client.
	ErrClientDisabled = errors.New("download client disabled")
	// ErrClientUnavailable reports an enabled client with no running session.
	ErrClientUnavailable = errors.New("download client unavailable")
	// ErrSessionChanged reports a delete whose expected session no longer matches.
	ErrSessionChanged = errors.New("download client session changed")
	// ErrInvalidAddition reports a missing or invalid torrent source.
	ErrInvalidAddition = errors.New("invalid addition")
)

// Pause pauses the named items on the running session.
func (q *Queue) Pause(ctx context.Context, clientID uuid.UUID, ids []string) error {
	session, err := q.actionSession(ctx, clientID)
	if err != nil {
		return err
	}
	return session.Pause(ctx, ids)
}

// Resume resumes the named items on the running session.
func (q *Queue) Resume(ctx context.Context, clientID uuid.UUID, ids []string) error {
	session, err := q.actionSession(ctx, clientID)
	if err != nil {
		return err
	}
	return session.Resume(ctx, ids)
}

// Delete removes the named items and optionally their data if the running session matches sessionID.
func (q *Queue) Delete(ctx context.Context, clientID, sessionID uuid.UUID, ids []string, deleteFiles bool) error {
	q.mu.Lock()
	var session Session
	if poller := q.clients[clientID]; poller != nil {
		if sessionID == uuid.Nil || poller.state.SessionID != sessionID {
			q.mu.Unlock()
			return ErrSessionChanged
		}
		session = poller.session
	}
	q.mu.Unlock()
	if session == nil {
		return q.inactiveClientError(ctx, clientID)
	}
	return session.Delete(ctx, ids, deleteFiles)
}

// Add validates the source and adds the torrent on the running session.
func (q *Queue) Add(ctx context.Context, clientID uuid.UUID, addition Addition) error {
	if !validAddition(addition) {
		return ErrInvalidAddition
	}
	session, err := q.actionSession(ctx, clientID)
	if err != nil {
		return err
	}
	return session.Add(ctx, addition)
}

// Categories returns the category names on the running session.
func (q *Queue) Categories(ctx context.Context, clientID uuid.UUID) ([]string, error) {
	session, err := q.actionSession(ctx, clientID)
	if err != nil {
		return nil, err
	}
	return session.Categories(ctx)
}

func (q *Queue) actionSession(ctx context.Context, id uuid.UUID) (Session, error) {
	q.mu.Lock()
	var session Session
	if poller := q.clients[id]; poller != nil {
		session = poller.session
	}
	q.mu.Unlock()
	if session != nil {
		return session, nil
	}
	return nil, q.inactiveClientError(ctx, id)
}

func (q *Queue) inactiveClientError(ctx context.Context, id uuid.UUID) error {
	client, err := q.store.Get(ctx, id)
	if err != nil {
		return err
	}
	if !client.Enabled {
		return ErrClientDisabled
	}
	return ErrClientUnavailable
}

func validAddition(addition Addition) bool {
	if addition.Magnet == "" {
		return len(addition.TorrentFile) > 0 && len(addition.TorrentFile) <= 8<<20
	}
	if len(addition.TorrentFile) != 0 || strings.ContainsAny(addition.Magnet, " \r\n\t") {
		return false
	}
	scheme, _, ok := strings.Cut(addition.Magnet, ":?")
	if !ok || !strings.EqualFold(scheme, "magnet") {
		return false
	}
	uri, err := url.Parse(addition.Magnet)
	if err != nil {
		return false
	}
	params, err := url.ParseQuery(uri.RawQuery)
	if err != nil {
		return false
	}
	for _, xt := range params["xt"] {
		if suffix, ok := strings.CutPrefix(xt, "urn:btih:"); ok && suffix != "" {
			return true
		}
		if suffix, ok := strings.CutPrefix(xt, "urn:btmh:"); ok && suffix != "" {
			return true
		}
	}
	return false
}
