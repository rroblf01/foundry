//go:build !windows && !plan9 && !js && !wasip1

package sqlite

import "syscall"

func lockFD(fd uintptr) error {
	return syscall.Flock(int(fd), syscall.LOCK_EX)
}

func unlockFD(fd uintptr) error {
	return syscall.Flock(int(fd), syscall.LOCK_UN)
}
