package tasks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// Job is a recurring unit of work that the manager runs one at a time.
type Job struct {
	Name TaskName // a task_name value, which is also its issue_source
	// Schedule is a cron expression of minutes and hours in server local time, such as
	// "0 3 * * *" or "*/15 * * * *". A job is due at its first match after its last run finished.
	Schedule string
	Backoff  func(failures int) time.Duration // wait after the nth consecutive failure; nil means Schedule
	Run      func(ctx context.Context, r *Report) error
}

// Failure fails a whole run. Its reason, subject and params become the job's run issue.
type Failure struct {
	Reason  IssueReason
	Subject string
	Message string
	Params  map[string]string
}

func (f *Failure) Error() string { return fmt.Sprintf("%s %s: %s", f.Reason, f.Subject, f.Message) }

// Report is a job's way of reporting issues during one run. It is valid only during that run.
type Report struct {
	store  *Store
	source IssueSource
	done   atomic.Bool
}

// Reconcile makes issues the current set of one of the job's scopes. It rejects the scope run.
func (r *Report) Reconcile(ctx context.Context, scope string, issues []Issue) error {
	if r.done.Load() {
		return errors.New("tasks: the report is valid only during its run")
	}
	return r.store.reconcileScope(ctx, r.source, scope, issues)
}

// State is where a job stands in the schedule.
type State int

// The states of a job.
const (
	Idle    State = iota // not due
	Pending              // due, waiting for the slot
	Running
)

// Status is a job's schedule and last run.
type Status struct {
	Name       TaskName
	State      State
	Queued     bool         // one more run requested during this one
	StartedAt  time.Time    // start of the last finished run; zero when it never ran
	FinishedAt time.Time    // end of the last finished run
	Failures   int          // consecutive failed runs
	Failure    *StoredIssue // the job's run issue, nil after a success
	NextAt     time.Time    // when it is due; zero while Pending or Running
}

// job is a registered Job and its schedule, which the manager's mutex guards.
type job struct {
	Job
	schedule  schedule
	handle    *Handle
	running   bool
	requested bool // due at once, ahead of jobs that are only due
	queued    bool // requested during the run in progress
	ran       bool
	failures  int
	due       time.Time // valid when ran
}

// Manager runs registered jobs one at a time, each when it is due.
type Manager struct {
	store *Store
	wake  chan struct{} // a request arrived

	mu      sync.Mutex
	jobs    []*job
	byName  map[TaskName]*job
	started bool
}

// NewManager returns a manager that keeps runs and issues in store.
func NewManager(store *Store) *Manager {
	return &Manager{store: store, wake: make(chan struct{}, 1), byName: map[TaskName]*job{}}
}

// Register adds entry and returns its Handle. It panics after Run, on a name registered twice and on
// an invalid Schedule.
func (m *Manager) Register(entry Job) *Handle {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.started:
		panic(fmt.Sprintf("tasks: job %q registered after Run", entry.Name))
	case m.byName[entry.Name] != nil:
		panic(fmt.Sprintf("tasks: job %q registered twice", entry.Name))
	}
	parsed, err := parseSchedule(entry.Schedule)
	if err != nil {
		panic(fmt.Sprintf("tasks: job %q: %v", entry.Name, err))
	}
	registered := &job{Job: entry, schedule: parsed}
	registered.handle = &Handle{m: m, entry: registered}
	m.jobs = append(m.jobs, registered)
	m.byName[entry.Name] = registered
	return registered.handle
}

// Request requests the job named name as its Handle does. It reports false when no job has that
// name.
func (m *Manager) Request(name TaskName) bool {
	m.mu.Lock()
	entry := m.byName[name]
	m.mu.Unlock()
	if entry == nil {
		return false
	}
	entry.handle.Request()
	return true
}

// List returns the status of every job in registration order.
func (m *Manager) List(ctx context.Context) ([]Status, error) {
	m.mu.Lock()
	now := time.Now()
	statuses := make([]Status, 0, len(m.jobs))
	for _, entry := range m.jobs {
		statuses = append(statuses, entry.scheduleStatus(now))
	}
	m.mu.Unlock()
	if err := m.store.loadRunOutcomes(ctx, statuses); err != nil {
		return nil, err
	}
	return statuses, nil
}

// Run reads the stored runs, then runs due jobs one at a time until ctx ends, and returns once
// the run in progress has returned. It returns an error only when the first read fails. It
// panics if called twice or when a result of Backoff is not positive.
func (m *Manager) Run(ctx context.Context) error {
	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		panic("tasks: the manager already ran")
	}
	m.started = true
	jobs := slices.Clone(m.jobs)
	m.mu.Unlock()

	runs, err := m.store.lastRuns(ctx)
	if err != nil {
		return err
	}
	for _, entry := range jobs {
		row, found := runs[entry.Name]
		if !found {
			continue
		}
		failures := int(row.Failures)
		due := entry.dueAfter(row.FinishedAt, failures)
		m.mu.Lock()
		entry.ran, entry.failures, entry.due = true, failures, due
		m.mu.Unlock()
	}

	for ctx.Err() == nil {
		next, due := m.next()
		if next != nil {
			m.run(ctx, next)
			continue
		}
		m.wait(ctx, due)
	}
	return nil
}

// wait returns when ctx ends, a request arrives or due, unless it is zero, passes.
func (m *Manager) wait(ctx context.Context, due time.Time) {
	var timeout <-chan time.Time
	if !due.IsZero() {
		timer := time.NewTimer(time.Until(due))
		defer timer.Stop()
		timeout = timer.C
	}
	select {
	case <-ctx.Done():
	case <-m.wake:
	case <-timeout:
	}
}

// next returns the job to run now: a requested one, then the one due earliest, then the first
// registered. Without one, it returns when the next job is due, or the zero time.
func (m *Manager) next() (best *job, nextDue time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for _, entry := range m.jobs {
		if !entry.requested && entry.ran && entry.due.After(now) {
			if nextDue.IsZero() || entry.due.Before(nextDue) {
				nextDue = entry.due
			}
			continue
		}
		if best == nil || (entry.requested && !best.requested) ||
			(entry.requested == best.requested && entry.due.Before(best.due)) {
			best = entry
		}
	}
	return best, nextDue
}

const recordTimeout = 5 * time.Second

// run runs entry and records the outcome, unless ctx ended first.
func (m *Manager) run(ctx context.Context, entry *job) {
	m.mu.Lock()
	entry.running, entry.requested = true, false
	failures := entry.failures
	m.mu.Unlock()

	report := &Report{store: m.store, source: IssueSource(entry.Name)}
	startedAt := time.Now()
	err := call(ctx, entry, report)
	report.done.Store(true)
	if ctx.Err() != nil {
		m.mu.Lock()
		entry.running = false
		m.mu.Unlock()
		return
	}
	finishedAt := time.Now().Truncate(time.Microsecond)

	var failure *Failure
	if err == nil {
		failures = 0
	} else {
		failures++
		if !errors.As(err, &failure) || failure == nil {
			message := fmt.Sprint(err)
			failure = &Failure{Reason: ReasonUnexpectedError, Subject: string(entry.Name), Params: map[string]string{"error": message}}
		}
		slog.ErrorContext(ctx, "task failed", "task", entry.Name, "failures", failures, "error", err)
	}
	due := entry.dueAfter(finishedAt, failures)
	// Shutdown waits for recording a completed callback, but never indefinitely.
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	recordErr := m.store.recordRun(recordCtx, entry.Name, startedAt, finishedAt, failures, failure)
	cancel()
	if recordErr != nil {
		slog.ErrorContext(ctx, "task run not recorded", "task", entry.Name, "error", recordErr)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	entry.running, entry.ran = false, true
	entry.failures, entry.due = failures, due
	if entry.queued {
		entry.requested, entry.queued = true, false
	}
}

func call(ctx context.Context, entry *job, report *Report) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return entry.Run(ctx, report)
}

// dueAfter returns when the job is due after a run that finished at finished and left failures
// consecutive failures.
func (entry *job) dueAfter(finished time.Time, failures int) time.Time {
	if failures == 0 || entry.Backoff == nil {
		return entry.schedule.next(finished)
	}
	wait := entry.Backoff(failures)
	if wait <= 0 {
		panic(fmt.Sprintf("tasks: job %q: non-positive backoff %v", entry.Name, wait))
	}
	return finished.Add(wait)
}

// Handle is a registered job.
type Handle struct {
	m     *Manager
	entry *job
}

// Request makes a waiting job due at once, and queues exactly one more run during a run. It
// never blocks.
func (h *Handle) Request() {
	h.m.mu.Lock()
	if h.entry.running {
		h.entry.queued = true
	} else {
		h.entry.requested = true
	}
	h.m.mu.Unlock()
	select {
	case h.m.wake <- struct{}{}:
	default:
	}
}

// Status returns the job's schedule and last recorded run, with its run issue as the failure.
func (h *Handle) Status(ctx context.Context) (Status, error) {
	h.m.mu.Lock()
	statuses := []Status{h.entry.scheduleStatus(time.Now())}
	h.m.mu.Unlock()
	if err := h.m.store.loadRunOutcomes(ctx, statuses); err != nil {
		return Status{}, err
	}
	return statuses[0], nil
}

// scheduleStatus reads the live schedule under the manager's mutex.
func (entry *job) scheduleStatus(now time.Time) Status {
	status := Status{Name: entry.Name, Queued: entry.queued}
	switch {
	case entry.running:
		status.State = Running
	case entry.requested || !entry.ran || !entry.due.After(now):
		status.State = Pending
	default:
		status.NextAt = entry.due
	}
	return status
}

// Clear reconciles a scope of the job empty. It rejects the scope run.
func (h *Handle) Clear(ctx context.Context, scope string) error {
	return h.m.store.reconcileScope(ctx, IssueSource(h.entry.Name), scope, nil)
}
