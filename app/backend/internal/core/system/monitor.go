// Package system samples host metrics on demand.
package system

import "context"

// Monitor reads procfs and probes the filesystems visible there.
type Monitor struct {
	procRoot string
	statfs   func(string) (Usage, error)
}

// CPUCounters is a CPU reading to use as the next sample's baseline.
type CPUCounters struct {
	total, busy uint64
	cores       int32
	valid       bool
}

// Status contains the measurements for one sampling interval.
type Status struct {
	CPUUsage         *float64
	CPUCores         int32
	MemoryUsedBytes  int64
	MemoryTotalBytes int64
	Filesystems      []Filesystem
}

// Filesystem reports space visible at a device's representative mount point.
type Filesystem struct {
	MountPoint     string
	FSType         string
	Unavailable    bool
	SizeBytes      int64
	UsedBytes      int64
	AvailableBytes int64
}

// Usage is the block accounting returned by statfs.
type Usage struct {
	Blocks          uint64
	FreeBlocks      uint64
	AvailableBlocks uint64
	FragmentSize    uint64
}

// New creates a monitor over a procfs root and a filesystem probe.
func New(procRoot string, statfs func(path string) (Usage, error)) *Monitor {
	return &Monitor{procRoot: procRoot, statfs: statfs}
}

// Sample returns the status since prev and the counters for the next call.
func (m *Monitor) Sample(ctx context.Context, prev CPUCounters) (Status, CPUCounters) {
	if m.procRoot == "" || ctx.Err() != nil {
		return Status{}, CPUCounters{}
	}
	cpu := m.ReadCPU()
	used, total := m.readMemory()
	status := Status{CPUCores: cpu.cores, MemoryUsedBytes: used, MemoryTotalBytes: total}
	if cpu.valid && prev.valid && cpu.total > prev.total && cpu.busy >= prev.busy {
		busy, total := cpu.busy-prev.busy, cpu.total-prev.total
		if busy <= total {
			usage := float64(busy) / float64(total)
			status.CPUUsage = &usage
		}
	}
	if m.statfs != nil {
		status.Filesystems = m.sampleFilesystems(ctx)
	}
	return status, cpu
}
