package downloadclients

import (
	"context"
	"errors"
	"net/url"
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

	errImportedDownloadChanged = errors.New("download changed before imported removal")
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

// Delete removes the named torrents and their data from the confirmed session.
func (q *Queue) Delete(ctx context.Context, clientID int32, sessionID uuid.UUID, ids []string) error {
	if q.activity == nil {
		return q.deleteFromSession(ctx, clientID, sessionID, ids, nil)
	}
	return q.activity.WithClient(ctx, clientID, func(locked *activity.Locked) error {
		return q.deleteFromSession(ctx, clientID, sessionID, ids, locked)
	})
}

// PrepareImportedRemoval verifies the live torrent and manifest before a settled import's
// deletion. Absence returns no action; a change returns an error so the importer reinspects.
// Call after checking settlement under the client's activity gate. Use the action at most once,
// immediately after verifying the library, while still holding the same gate.
func (q *Queue) PrepareImportedRemoval(ctx context.Context, clientID int32, sessionID uuid.UUID, item Item, inspected Manifest, locked *activity.Locked) (func() error, error) {
	if locked == nil {
		return nil, nil
	}
	session, err := q.expectedSession(ctx, clientID, sessionID)
	if err != nil {
		return nil, err
	}
	if !locked.Ready(sessionID) {
		return nil, ErrClientUnavailable
	}
	ids := []string{item.ID}
	present, err := checkLiveImport(ctx, session, ids, item)
	if err != nil || !present {
		return nil, err
	}
	fresh, err := session.Files(ctx, item.ID)
	if err != nil {
		return nil, err
	}
	if !sameImportManifest(inspected, fresh) {
		return nil, errImportedDownloadChanged
	}
	return func() error {
		// The torrent can change while its manifest or library copies are being read.
		present, err := checkLiveImport(ctx, session, ids, item)
		if err != nil || !present {
			return err
		}
		q.mu.Lock()
		current := q.currentSession(clientID, sessionID)
		q.mu.Unlock()
		if !current {
			return ErrSessionChanged
		}
		return deleteAndRecord(ctx, session, ids, locked.RemovedImported)
	}, nil
}

func checkLiveImport(ctx context.Context, session Session, ids []string, item Item) (bool, error) {
	items, err := liveItems(ctx, session, ids)
	if err != nil {
		return false, err
	}
	for _, live := range items {
		if live.ID != item.ID && live.AlternateID != item.ID {
			continue
		}
		if live.Status != Completed || !sameTorrent(live, item) {
			return false, errImportedDownloadChanged
		}
		return true, nil
	}
	return false, nil
}

// currentSession is called with mu held.
func (q *Queue) currentSession(clientID int32, sessionID uuid.UUID) bool {
	poller := q.clients[clientID]
	return poller != nil && poller.session != nil && sessionID != uuid.Nil && poller.state.SessionID == sessionID
}

func (q *Queue) deleteFromSession(ctx context.Context, clientID int32, sessionID uuid.UUID, ids []string, locked *activity.Locked) error {
	session, err := q.expectedSession(ctx, clientID, sessionID)
	if err != nil {
		return err
	}
	if locked == nil {
		return session.Delete(ctx, ids, true)
	}
	if !locked.Ready(sessionID) {
		return ErrClientUnavailable
	}
	return deleteLive(ctx, session, ids, nil, locked.Removed)
}

func deleteLive(ctx context.Context, session Session, ids []string, eligible func(Item) bool, record func(context.Context, []string) error) error {
	items, err := liveItems(ctx, session, ids)
	if err != nil {
		return err
	}
	present := make(map[string]bool, len(items))
	for _, item := range items {
		present[item.ID] = eligible == nil || eligible(item)
	}
	var live []string
	for _, id := range ids {
		if present[id] {
			live = append(live, id)
		}
	}
	if len(live) == 0 {
		return nil
	}
	return deleteAndRecord(ctx, session, live, record)
}

func deleteAndRecord(ctx context.Context, session Session, ids []string, record func(context.Context, []string) error) error {
	if err := session.Delete(ctx, ids, true); err != nil {
		return err
	}
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return record(recordCtx, ids)
}

func liveItems(ctx context.Context, session Session, ids []string) ([]Item, error) {
	if lookup, ok := session.(interface {
		LiveItems(context.Context, []string) ([]Item, error)
	}); ok {
		return lookup.LiveItems(ctx, ids)
	}
	return session.Poll(ctx)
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

// expectedSession returns the running session when sessionID, which must be nonzero, names it.
func (q *Queue) expectedSession(ctx context.Context, clientID int32, sessionID uuid.UUID) (Session, error) {
	q.mu.Lock()
	var session Session
	if poller := q.clients[clientID]; poller != nil {
		if sessionID == uuid.Nil || poller.state.SessionID != sessionID {
			q.mu.Unlock()
			return nil, ErrSessionChanged
		}
		session = poller.session
	}
	q.mu.Unlock()
	if session == nil {
		return nil, q.inactiveClientError(ctx, clientID)
	}
	return session, nil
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
