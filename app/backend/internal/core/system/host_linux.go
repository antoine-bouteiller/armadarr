package system

import "syscall"

// NewHost creates a monitor for the running host and its mount namespace.
func NewHost() *Monitor {
	return New("/proc", hostStatfs)
}

func hostStatfs(path string) (Usage, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return Usage{}, err
	}
	if stat.Frsize <= 0 {
		return Usage{}, syscall.EINVAL
	}
	return Usage{
		Blocks: stat.Blocks, FreeBlocks: stat.Bfree,
		AvailableBlocks: stat.Bavail, FragmentSize: uint64(stat.Frsize),
	}, nil
}
