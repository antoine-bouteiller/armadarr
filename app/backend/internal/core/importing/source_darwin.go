package importing

import (
	"syscall"
	"unsafe"
)

// Darwin's descriptor-relative calls are not exported by the syscall package.
// These numbers are defined in XNU's bsd/kern/syscalls.master.
const (
	importOpenatTrap = 463
	importLinkatTrap = 471
)

func importOpenat(dir int, name string, flags int) (int, error) {
	path, err := syscall.BytePtrFromString(name)
	if err != nil {
		return -1, err
	}
	fd, _, errno := syscall.Syscall6(importOpenatTrap, uintptr(dir), uintptr(unsafe.Pointer(path)), uintptr(flags), 0, 0, 0) //nolint:gosec // openat takes a NUL-terminated pathname for the duration of the syscall.
	if errno != 0 {
		return -1, errno
	}
	return int(fd), nil
}
