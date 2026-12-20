//go:build !windows && !plan9 && !js && !wasip1

package sqlite

import "syscall"

func lockFD(fd uintptr) error {
	return syscall.Flock(int(fd), syscall.LOCK_EX)
}

func lockSharedFD(fd uintptr) error {
	return syscall.Flock(int(fd), syscall.LOCK_SH)
}

func unlockFD(fd uintptr) error {
	return syscall.Flock(int(fd), syscall.LOCK_UN)
}
