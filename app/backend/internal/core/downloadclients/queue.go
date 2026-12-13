package downloadclients

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/task"
)

const (
	pollInterval     = 2 * time.Second
	unreachablePolls = 2
)

// Queue keeps a live view of enabled download clients. Its lifetime is owned by Run.
type Queue struct {
	store   *Store
	drivers map[Kind]Driver
	issues  *tasks.Reporter
	ready   chan struct{}
	now     func() time.Time

	activity *activity.Store
	identify func() activity.Identify

	// Serialize lifecycle changes separately: Group.Start and Group.Stop can wait
	// for polls, which must be able to acquire mu to finish.
	lifecycle sync.Mutex
	ctx       context.Context
	group     *task.Group[int32]

	mu           sync.Mutex
	clients      map[int32]*clientPoller
	subscribers  map[chan Event]func() bool
	speedHistory []int64
	closed       bool
}

type clientPoller struct {
	config  Client
	session Session
	state   ClientState
	items   map[string]Item

	// Only the poll task touches these until the group has stopped it.
	failures int
	cleanup  stallCleanup
}

// NewQueue builds a queue over the store and registered drivers.
func NewQueue(store *Store, drivers []Driver, issues *tasks.Reporter) *Queue {
	byKind := make(map[Kind]Driver, len(drivers))
	for _, driver := range drivers {
		byKind[driver.Kind()] = driver
	}
	return &Queue{
		store: store, drivers: byKind, issues: issues, ready: make(chan struct{}), now: time.Now,
		clients: make(map[int32]*clientPoller), subscribers: make(map[chan Event]func() bool),
	}
}

// SetActivity installs the shared submission/poll/delete gate. Call before Run.
// The factory is called at most once per poll, only when reconciliation needs a match.
func (q *Queue) SetActivity(store *activity.Store, identify func() activity.Identify) {
	q.activity, q.identify = store, identify
}

// Session returns the configuration and generation of the running session.
func (q *Queue) Session(id int32) (Client, uuid.UUID, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	poller := q.clients[id]
	if poller == nil || poller.session == nil {
		return Client{}, uuid.Nil, false
	}
	config := poller.config
	config.Settings = slices.Clone(config.Settings)
	return config, poller.state.SessionID, true
}

// Ready closes once Run has initialized every enabled client, without waiting for its first poll.
// Startup errors are returned by Run instead.
func (q *Queue) Ready() <-chan struct{} { return q.ready }

// Run loads the stored clients, starts enabled pollers, and waits for them to stop on cancellation.
// Run is called once per Queue.
func (q *Queue) Run(ctx context.Context) error {
	clients, err := q.store.List(ctx)
	if err != nil {
		q.closeSubscriptions()
		return err
	}
	q.run(ctx, clients)
	return nil
}

func (q *Queue) run(ctx context.Context, clients []Client) {
	group := task.NewGroup[int32](ctx)
	q.lifecycle.Lock()
	q.ctx, q.group = ctx, group
	for _, client := range clients {
		if ctx.Err() != nil {
			break
		}
		if client.Enabled {
			q.start(client)
		}
	}
	ticker := time.NewTicker(speedSampleInterval)
	if ctx.Err() == nil {
		close(q.ready)
	}
	q.lifecycle.Unlock()

	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-ticker.C:
			q.sampleSpeed()
		}
	}
	ticker.Stop()
	q.closeSubscriptions()
	group.Wait()
	q.lifecycle.Lock()
	q.ctx, q.group = nil, nil
	q.lifecycle.Unlock()
}

// Start replaces the client's poller with one for the supplied settings. A disabled client is stopped.
// Call Start after Ready closes, and after storing the new settings.
func (q *Queue) Start(client Client) {
	if !client.Enabled {
		q.Stop(client.ID)
		return
	}
	q.lifecycle.Lock()
	defer q.lifecycle.Unlock()
	if q.group != nil && q.ctx.Err() == nil {
		q.start(client)
	}
}

// start runs with lifecycle held, never with mu held when changing tasks.
func (q *Queue) start(client Client) {
	session, err := q.openSession(client)
	q.group.Stop(client.ID)
	if q.ctx.Err() == nil {
		if err != nil {
			q.reportFailure(q.ctx, client, "client_misconfigured", err)
		} else {
			q.reconcileIssues(q.ctx, client.ID, nil)
		}
	}

	q.mu.Lock()
	if q.ctx.Err() != nil {
		q.mu.Unlock()
		return
	}
	poller := q.clients[client.ID]
	if poller == nil {
		poller = &clientPoller{}
		q.clients[client.ID] = poller
	}
	state := ClientState{Status: Connecting}
	if err != nil {
		state = ClientState{Status: ConnectionUnreachable, Error: err.Error()}
		session = nil
	} else if session != nil {
		state.SessionID = uuid.New()
	}
	client.Settings = slices.Clone(client.Settings)
	poller.config = client
	poller.session = session
	poller.failures = 0
	poller.cleanup = stallCleanup{}
	q.setState(client.ID, poller, state)
	q.mu.Unlock()

	if session != nil {
		q.group.Start(client.ID, task.Task{
			Name: "download client " + strconv.Itoa(int(client.ID)), Every: pollInterval, Backoff: pollBackoff,
			Run: func(ctx context.Context) error { return q.poll(ctx, client, poller, session, state.SessionID) },
		})
	}
}

func (q *Queue) openSession(client Client) (Session, error) {
	driver, ok := q.drivers[client.Kind]
	if !ok {
		return nil, fmt.Errorf("unknown download client kind %q", client.Kind)
	}
	if !client.HasPassword {
		return driver.Open(client.Settings, nil)
	}
	credentials, err := q.store.OpenSecrets(client)
	if err != nil {
		return nil, err
	}
	return driver.Open(client.Settings, credentials)
}

func pollBackoff(failures int) time.Duration {
	// The sixth delay (2s * 32) would already exceed a minute.
	if failures >= 6 {
		return time.Minute
	}
	return pollInterval << (failures - 1)
}

func (q *Queue) poll(ctx context.Context, client Client, poller *clientPoller, session Session, sessionID uuid.UUID) error {
	run := func(locked *activity.Locked) error {
		return q.pollSession(ctx, client, poller, session, sessionID, locked)
	}
	if q.activity != nil {
		return q.activity.WithClient(ctx, client.ID, run)
	}
	return run(nil)
}

func (q *Queue) pollSession(ctx context.Context, client Client, poller *clientPoller, session Session, sessionID uuid.UUID, locked *activity.Locked) error {
	// Deletion retires the session under the activity gate before joining the poll task.
	q.mu.Lock()
	current := q.currentSession(client.ID, sessionID)
	q.mu.Unlock()
	if !current {
		return nil
	}
	items, err := session.Poll(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// Lifecycle replacement cancels and joins this task before changing the session.
	if locked != nil {
		if err == nil {
			items, err = q.reconcileActivity(ctx, locked, client, sessionID, items)
		}
		if err != nil {
			// Keep last-known presence and coverage, but require a fresh observation for dispatch.
			locked.Uncertain()
		} else if ctx.Err() == nil {
			if err := poller.cleanup.observe(ctx, q.now(), items, session, locked); err != nil && ctx.Err() == nil {
				slog.ErrorContext(ctx, "stalled download cleanup failed", "client", client.ID, "error", err)
			}
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	id := client.ID
	if err != nil {
		poller.failures++
		if poller.failures >= unreachablePolls {
			q.reportFailure(ctx, client, "client_unreachable", err)
		}
	} else {
		poller.failures = 0
		q.reconcileIssues(ctx, id, nil)
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !q.currentSession(id, sessionID) {
		return ErrSessionChanged
	}
	if err != nil {
		q.setState(id, poller, ClientState{Status: ConnectionUnreachable, Error: err.Error(), SessionID: sessionID})
		return err
	}
	// Publish the new items before subscribers can act on the connected session.
	q.updateItems(id, poller, items)
	q.setState(id, poller, ClientState{Status: Connected, SessionID: sessionID})
	return nil
}

func (q *Queue) reportFailure(ctx context.Context, client Client, reason tasks.IssueReason, err error) {
	q.reconcileIssues(ctx, client.ID, []tasks.Issue{{
		Subject: strconv.Itoa(int(client.ID)), Reason: reason,
		Params: map[string]string{"name": client.Name, "error": err.Error()},
	}})
}

func (q *Queue) reconcileIssues(ctx context.Context, id int32, issues []tasks.Issue) {
	if q.issues == nil {
		return
	}
	if err := q.issues.Reconcile(ctx, strconv.Itoa(int(id)), issues); err != nil && !errors.Is(err, context.Canceled) {
		slog.ErrorContext(ctx, "download client issues not reconciled", "client", id, "error", err)
	}
}

// setState, updateItems and snapshot are called with mu held.
func (q *Queue) setState(id int32, poller *clientPoller, state ClientState) {
	if poller.state != state {
		poller.state = state
		q.publish(ClientStateChanged{ClientID: id, State: state})
	}
}

func (q *Queue) updateItems(id int32, poller *clientPoller, items []Item) {
	next := make(map[string]Item, len(items))
	for _, item := range items {
		next[item.ID] = item
	}
	event := ItemsChanged{ClientID: id}
	for id, item := range next {
		if old, ok := poller.items[id]; ok && sameItem(old, item) {
			continue
		}
		event.Upserted = append(event.Upserted, item)
	}
	for id := range poller.items {
		if _, ok := next[id]; !ok {
			event.Removed = append(event.Removed, id)
		}
	}
	poller.items = next
	if len(event.Upserted) != 0 || len(event.Removed) != 0 {
		sortItems(event.Upserted)
		slices.Sort(event.Removed)
		q.publish(event)
	}
}

// Snapshot returns an independent copy of the queue's latest view.
func (q *Queue) Snapshot() []ClientQueue {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.snapshot()
}

func (q *Queue) snapshot() []ClientQueue {
	snapshot := make([]ClientQueue, 0, len(q.clients))
	for id, poller := range q.clients {
		queue := ClientQueue{ClientID: id, State: poller.state, Items: make([]Item, 0, len(poller.items))}
		for _, item := range poller.items {
			queue.Items = append(queue.Items, item.clone())
		}
		sortItems(queue.Items)
		snapshot = append(snapshot, queue)
	}
	slices.SortFunc(snapshot, func(a, b ClientQueue) int { return cmp.Compare(a.ClientID, b.ClientID) })
	return snapshot
}

func sortItems(items []Item) {
	slices.SortFunc(items, func(a, b Item) int { return strings.Compare(a.ID, b.ID) })
}
