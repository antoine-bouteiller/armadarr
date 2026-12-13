package system

import (
	"context"
	"math"
	"math/bits"
	"sync"
	"time"
)

var inFlight = struct {
	sync.Mutex
	byPath map[string]*probe
}{byPath: make(map[string]*probe)}

type probe struct {
	done     chan struct{}
	usage    Usage
	err      error
	finished time.Time
}

type pendingProbe struct {
	*probe
	deadline time.Time
}

func (m *Monitor) sampleFilesystems(ctx context.Context) []Filesystem {
	mounts := m.readMounts()
	pending := make([]pendingProbe, len(mounts))
	// Start all probes before waiting, so the deadlines do not add up.
	for i, entry := range mounts {
		if ctx.Err() != nil {
			return nil
		}
		deadline := time.Now().Add(time.Second)
		pending[i] = pendingProbe{m.startProbe(entry.point), deadline}
	}

	var filesystems []Filesystem
	for i, entry := range mounts {
		usage, ok := pending[i].wait(ctx)
		if ok && usage.Blocks == 0 {
			continue
		}
		disk := Filesystem{MountPoint: entry.point, FSType: entry.fsType, Unavailable: true}
		if ok && usage.FreeBlocks <= usage.Blocks {
			size, sizeOK := bytesFor(usage.Blocks, usage.FragmentSize)
			used, usedOK := bytesFor(usage.Blocks-usage.FreeBlocks, usage.FragmentSize)
			available, availableOK := bytesFor(usage.AvailableBlocks, usage.FragmentSize)
			if sizeOK && usedOK && availableOK {
				disk.SizeBytes, disk.UsedBytes, disk.AvailableBytes, disk.Unavailable = size, used, available, false
			}
		}
		filesystems = append(filesystems, disk)
	}
	return filesystems
}

func bytesFor(blocks, fragmentSize uint64) (int64, bool) {
	high, low := bits.Mul64(blocks, fragmentSize)
	if high != 0 || low > math.MaxInt64 {
		return 0, false
	}
	return int64(low), true
}

func (m *Monitor) startProbe(path string) *probe {
	inFlight.Lock()
	defer inFlight.Unlock()
	if running := inFlight.byPath[path]; running != nil {
		return running
	}
	call := &probe{done: make(chan struct{})}
	inFlight.byPath[path] = call
	go func() {
		// A kernel statfs cannot be cancelled. Keep this entry until it returns,
		// independently of any stream's deadline or cancellation.
		call.usage, call.err = m.statfs(path)
		call.finished = time.Now()
		inFlight.Lock()
		delete(inFlight.byPath, path)
		close(call.done)
		inFlight.Unlock()
	}()
	return call
}

func (p pendingProbe) wait(ctx context.Context) (Usage, bool) {
	ctx, cancel := context.WithDeadline(ctx, p.deadline)
	defer cancel()
	select {
	case <-p.done:
	case <-ctx.Done():
	}
	// A preceding mount may have used up the wait while this one finished in time.
	select {
	case <-p.done:
		return p.usage, p.err == nil && !p.finished.After(p.deadline)
	default:
		return Usage{}, false
	}
}
