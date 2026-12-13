package system

import (
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

type mount struct {
	id, parent, device, point, fsType string
}

var mountEscapes = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)

func (m *Monitor) readMounts() []mount {
	data, _ := os.ReadFile(filepath.Join(m.procRoot, "self", "mountinfo"))
	byID := make(map[string]mount)
	for line := range strings.Lines(string(data)) {
		left, right, ok := strings.Cut(line, " - ")
		fields, fs := strings.Fields(left), strings.Fields(right)
		if ok && len(fields) >= 6 && strings.HasPrefix(fields[4], "/") && len(fs) >= 3 {
			entry := mount{fields[0], fields[1], fields[2], mountEscapes.Replace(fields[4]), fs[0]}
			byID[entry.id] = entry
		}
	}

	// In mountinfo, an overmount is attached to the covered mount at the same path.
	covered := make(map[string]bool)
	for _, entry := range byID {
		if parent, ok := byID[entry.parent]; ok && parent.id != entry.id && parent.point == entry.point {
			covered[parent.id] = true
		}
	}
	ordered := slices.Collect(maps.Values(byID))
	slices.SortFunc(ordered, func(a, b mount) int {
		if n := len(a.point) - len(b.point); n != 0 {
			return n
		}
		return strings.Compare(a.point, b.point)
	})
	visible := make(map[string]string)
	seenDevice := make(map[string]bool)
	var result []mount
	for _, entry := range ordered {
		if covered[entry.id] {
			continue
		}
		// Skip the lower layers at this path. The nearest visible mount above
		// it must be the stack's parent, or that mount hides the whole stack.
		parentID := entry.parent
		for parent := byID[parentID]; parent.point == entry.point && parent.id != parent.parent; parent = byID[parentID] {
			parentID = parent.parent
		}
		if nearest := visibleParent(entry.point, visible); nearest != "" && nearest != parentID {
			continue
		}
		visible[entry.point] = entry.id
		// Even excluded types affect what is visible beneath them.
		if !ignoredType(entry.fsType) && !seenDevice[entry.device] {
			seenDevice[entry.device] = true
			result = append(result, entry)
		}
	}
	slices.SortFunc(result, func(a, b mount) int { return strings.Compare(a.point, b.point) })
	return result
}

func visibleParent(point string, visible map[string]string) string {
	for point != "/" {
		point = path.Dir(point)
		if id := visible[point]; id != "" {
			return id
		}
	}
	return ""
}

// overlay mounts are container root filesystems backed by another disk, and
// vfat is in practice the EFI system partition.
func ignoredType(fsType string) bool {
	switch fsType {
	case "autofs", "bpf", "cgroup", "cgroup2", "configfs", "debugfs", "devpts", "devtmpfs", "efivarfs",
		"fusectl", "hugetlbfs", "mqueue", "nsfs", "proc", "pstore", "ramfs", "rpc_pipefs", "securityfs",
		"squashfs", "sysfs", "tmpfs", "tracefs", "binfmt_misc", "overlay", "vfat":
		return true
	}
	return false
}
