package system

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ReadCPU reads just the CPU counters, without probing filesystems.
func (m *Monitor) ReadCPU() CPUCounters {
	if m.procRoot == "" {
		return CPUCounters{}
	}
	data, _ := os.ReadFile(filepath.Join(m.procRoot, "stat"))
	var cpu CPUCounters
	for line := range strings.Lines(string(data)) {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if fields[0] == "cpu" {
			cpu.total, cpu.busy, cpu.valid = parseCPU(fields[1:])
		} else if number, ok := strings.CutPrefix(fields[0], "cpu"); ok {
			if _, err := strconv.ParseUint(number, 10, 32); err == nil {
				cpu.cores++
			}
		}
	}
	return cpu
}

func parseCPU(fields []string) (total, busy uint64, valid bool) {
	if len(fields) < 4 {
		return 0, 0, false
	}
	// Guest time is already counted in user and nice.
	for i, value := range fields[:min(len(fields), 8)] {
		ticks, err := strconv.ParseUint(value, 10, 64)
		if err != nil {
			return 0, 0, false
		}
		total += ticks
		if i != 3 && i != 4 { // idle and iowait
			busy += ticks
		}
	}
	return total, busy, true
}

func (m *Monitor) readMemory() (used, total int64) {
	data, _ := os.ReadFile(filepath.Join(m.procRoot, "meminfo"))
	var available int64
	var known bool
	for line := range strings.Lines(string(data)) {
		fields := strings.Fields(line)
		if len(fields) != 3 || fields[2] != "kB" || (fields[0] != "MemTotal:" && fields[0] != "MemAvailable:") {
			continue
		}
		kib, err := strconv.ParseUint(fields[1], 10, 53)
		if err != nil {
			continue
		}
		if fields[0] == "MemTotal:" {
			total = int64(kib * 1024)
		} else {
			available, known = int64(kib*1024), true
		}
	}
	if !known || total == 0 || available > total {
		return 0, 0
	}
	return total - available, total
}
