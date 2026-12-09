package downloadclients

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
)

var (
	// ErrClientDisabled reports an action on a configured but disabled client.
	ErrClientDisabled = errors.New("download client disabled")
	// ErrClientUnavailable reports an enabled client with no running session.
	ErrClientUnavailable = errors.New("download client unavailable")
	// ErrSessionChanged reports an action whose expected session no longer matches.
	ErrSessionChanged = errors.New("download client session changed")
	// ErrInvalidAddition reports a missing or invalid torrent source.
	ErrInvalidAddition = errors.New("invalid addition")
	// ErrUnconfirmedAdd means an add may have changed the queue despite its response.
	ErrUnconfirmedAdd = errors.New("torrent addition not confirmed")
)

// Pause pauses the named items on the running session.
func (q *Queue) Pause(ctx context.Context, clientID int32, ids []string) error {
	session, err := q.actionSession(ctx, clientID)
	if err != nil {
		return err
	}
	return session.Pause(ctx, ids)
}

// Resume resumes the named items on the running session.
func (q *Queue) Resume(ctx context.Context, clientID int32, ids []string) error {
	session, err := q.actionSession(ctx, clientID)
	if err != nil {
		return err
	}
	return session.Resume(ctx, ids)
}

// Delete removes the named items and optionally their data if the running session matches sessionID.
func (q *Queue) Delete(ctx context.Context, clientID int32, sessionID uuid.UUID, ids []string, deleteFiles bool) error {
	if q.activity == nil {
		return q.deleteFromSession(ctx, clientID, sessionID, ids, deleteFiles, nil)
	}
	return q.activity.WithClient(ctx, clientID, func(locked *activity.Locked) error {
		return q.deleteFromSession(ctx, clientID, sessionID, ids, deleteFiles, locked)
	})
}

// currentSession is called with mu held.
func (q *Queue) currentSession(clientID int32, sessionID uuid.UUID) bool {
	poller := q.clients[clientID]
	return poller != nil && poller.session != nil && sessionID != uuid.Nil && poller.state.SessionID == sessionID
}

func (q *Queue) deleteFromSession(ctx context.Context, clientID int32, sessionID uuid.UUID, ids []string, deleteFiles bool, locked *activity.Locked) error {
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
	if locked == nil {
		return session.Delete(ctx, ids, deleteFiles)
	}
	if !locked.Ready(sessionID) {
		return ErrClientUnavailable
	}
	live, err := liveItemIDs(ctx, session, ids)
	if err != nil || len(live) == 0 {
		return err
	}
	if err := session.Delete(ctx, live, deleteFiles); err != nil {
		return err
	}
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return locked.Removed(recordCtx, live)
}

func liveItemIDs(ctx context.Context, session Session, ids []string) ([]string, error) {
	var present []string
	if lookup, ok := session.(interface {
		LiveItemIDs(context.Context, []string) ([]string, error)
	}); ok {
		var err error
		present, err = lookup.LiveItemIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
	} else {
		items, err := session.Poll(ctx)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			present = append(present, item.ID)
		}
	}
	var live []string
	for _, id := range ids {
		if slices.Contains(present, id) {
			live = append(live, id)
		}
	}
	return live, nil
}

// Add validates the source and adds the torrent on the running session.
func (q *Queue) Add(ctx context.Context, clientID int32, addition Addition) error {
	if !validAddition(addition) {
		return ErrInvalidAddition
	}
	add := func(locked *activity.Locked) error {
		session, err := q.actionSession(ctx, clientID)
		if err != nil {
			return err
		}
		err = session.Add(ctx, addition)
		if locked != nil && !DefiniteAddRefusal(err) {
			// The old queue view may not include this torrent. Fence grabbing until
			// a poll sees the client again, without manufacturing a grab record.
			locked.Uncertain()
		}
		return err
	}
	if q.activity != nil {
		return q.activity.WithClient(ctx, clientID, add)
	}
	return add(nil)
}

// DefiniteAddRefusal reports when an add failed without changing queue presence.
func DefiniteAddRefusal(err error) bool {
	if errors.Is(err, ErrInvalidAddition) || errors.Is(err, ErrClientNotFound) ||
		errors.Is(err, ErrClientDisabled) || errors.Is(err, ErrClientUnavailable) || errors.Is(err, ErrSessionChanged) {
		return true
	}
	var failure *Error
	return errors.As(err, &failure) && (failure.Reason == Unauthorized ||
		failure.Reason == Rejected && !errors.Is(err, ErrUnconfirmedAdd))
}

// Categories returns the category names on the running session.
func (q *Queue) Categories(ctx context.Context, clientID int32) ([]string, error) {
	session, err := q.actionSession(ctx, clientID)
	if err != nil {
		return nil, err
	}
	return session.Categories(ctx)
}

func (q *Queue) actionSession(ctx context.Context, id int32) (Session, error) {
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

func (q *Queue) inactiveClientError(ctx context.Context, id int32) error {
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
