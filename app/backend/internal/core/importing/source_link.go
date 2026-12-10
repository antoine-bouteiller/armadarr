package importing

import (
	"syscall"
	"unsafe"
)

func importLinkat(oldDir int, oldName string, newDir int, newName string) error {
	oldPath, err := syscall.BytePtrFromString(oldName)
	if err != nil {
		return err
	}
	newPath, err := syscall.BytePtrFromString(newName)
	if err != nil {
		return err
	}
	_, _, errno := syscall.Syscall6(importLinkatTrap, uintptr(oldDir), uintptr(unsafe.Pointer(oldPath)), uintptr(newDir), uintptr(unsafe.Pointer(newPath)), 0, 0) //nolint:gosec // linkat takes both NUL-terminated pathnames for the duration of the syscall.
	if errno != 0 {
		return errno
	}
	return nil
}
