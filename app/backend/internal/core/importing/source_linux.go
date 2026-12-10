package importing

import "syscall"

func importOpenat(dir int, name string, flags int) (int, error) {
	return syscall.Openat(dir, name, flags, 0)
}

const importLinkatTrap = syscall.SYS_LINKAT
