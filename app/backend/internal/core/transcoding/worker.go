package transcoding

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

type (
	// Key identifies the logical source at discovery time and the language rules applied to it.
	Key struct {
		Source    string
		Identity  library.FileIdentity
		Original  string
		Languages library.Languages
	}
	// Job queues closures, not open files. Open must perform a confined open at dequeue.
	// Prepare cleans up failures; Publish owns successful stages and journal recovery.
	Job struct {
		Open    func(context.Context) (*os.File, error)
		Prepare func(context.Context, *os.File) (Prepared, error)
		Publish func(context.Context, *os.File, Prepared) error
		// OnOutcome runs once for elected work before terminal completion, unless the
		// worker is shutting down. Its returned error is joined with the job error.
		OnOutcome func(context.Context, error) error
	}
	// Worker admits distinct jobs in FIFO order and runs one job through publication at a time.
	Worker struct {
		ctx           context.Context
		cancel        context.CancelFunc
		stopped, wake chan struct{}
		mu            sync.Mutex
		queue         []*entry
		active        map[Key]*outcome
	}
	outcome struct {
		prepared, finished   chan struct{}
		prepareErr, finalErr error
	}
	entry struct {
		key    Key
		job    Job
		result *outcome
	}
)

// Ticket carries only status, including for a submitter coalesced during publication.
type Ticket struct {
	Coalesced bool
	result    *outcome
}

// NewWorker starts the worker for the lifetime of ctx or until Close.
func NewWorker(ctx context.Context) *Worker {
	ctx, cancel := context.WithCancel(ctx)
	w := &Worker{ctx: ctx, cancel: cancel, stopped: make(chan struct{}), wake: make(chan struct{}, 1), active: make(map[Key]*outcome)}
	go w.run()
	return w
}

// Submit admits or joins work without waiting for a probe, encode, or install.
func (w *Worker) Submit(key Key, job Job) (Ticket, error) {
	key.Original = trackLanguage(key.Original)
	key.Languages = library.Languages{Native: library.NormalizeLanguage(key.Languages.Native), Foreign: library.NormalizeLanguage(key.Languages.Foreign)}
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.ctx.Err(); err != nil {
		return Ticket{}, err
	}
	if existing := w.active[key]; existing != nil {
		return Ticket{true, existing}, nil
	}
	result := &outcome{prepared: make(chan struct{}), finished: make(chan struct{})}
	w.active[key] = result
	w.queue = append(w.queue, &entry{key, job, result})
	select {
	case w.wake <- struct{}{}:
	default:
	}
	return Ticket{false, result}, nil
}

func (w *Worker) run() {
	defer close(w.stopped)
	for {
		w.mu.Lock()
		if len(w.queue) == 0 {
			stopping := w.ctx.Err() != nil
			w.mu.Unlock()
			if stopping {
				return
			}
			select {
			case <-w.ctx.Done():
			case <-w.wake:
			}
			continue
		}
		current := w.queue[0]
		w.queue[0] = nil
		w.queue = w.queue[1:]
		w.mu.Unlock()
		err := current.execute(w.ctx)
		w.mu.Lock()
		delete(w.active, current.key)
		current.result.finalErr = err
		close(current.result.finished)
		w.mu.Unlock()
	}
}

func (e *entry) execute(ctx context.Context) error {
	var file *os.File
	var prepared Prepared
	err := ctx.Err()
	if err == nil {
		file, err = e.job.Open(ctx)
	}
	if err == nil {
		defer file.Close()
		var info os.FileInfo
		info, err = file.Stat()
		if err == nil && (!info.Mode().IsRegular() || library.IdentifyFile(info) != e.key.Identity) {
			err = fmt.Errorf("source changed: %s", e.key.Source)
		}
		if err == nil {
			_, err = file.Seek(0, io.SeekStart)
		}
	}
	if err == nil {
		prepared, err = e.job.Prepare(ctx, file)
	}
	ready := err == nil
	if ready {
		close(e.result.prepared)
		err = e.job.Publish(ctx, file, prepared)
	}
	if e.job.OnOutcome != nil && ctx.Err() == nil {
		if reportErr := e.job.OnOutcome(ctx, err); reportErr != nil {
			err = errors.Join(err, reportErr)
		}
	}
	if !ready {
		// Preparation failures are terminal; expose them only after reporting.
		e.result.prepareErr = err
		close(e.result.prepared)
	}
	return err
}

// Close cancels active preparation, rejects new work and waits for the final callback.
func (w *Worker) Close() { w.cancel(); <-w.stopped }

// WaitPrepared waits for preparation, not installation. Canceling a wait does not cancel shared work.
func (t Ticket) WaitPrepared(ctx context.Context) error {
	select {
	case <-t.result.prepared:
		return t.result.prepareErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Wait waits for terminal publication (or a preparation failure).
func (t Ticket) Wait(ctx context.Context) error {
	select {
	case <-t.result.finished:
		return t.result.finalErr
	case <-ctx.Done():
		return ctx.Err()
	}
}
