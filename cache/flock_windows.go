//go:build windows

package cache

import (
	"syscall"
	"unsafe"
)

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = kernel32.NewProc("LockFileEx")
	procUnlockFileEx = kernel32.NewProc("UnlockFileEx")
)

const lockfileExclusiveLock = 2

// lockFD takes an exclusive lock on the first byte of the file, waiting for
// other processes to release it.
func lockFD(fd uintptr) error {
	var overlapped syscall.Overlapped
	ok, _, err := procLockFileEx.Call(fd, lockfileExclusiveLock, 0, 1, 0, uintptr(unsafe.Pointer(&overlapped)))
	if ok == 0 {
		return err
	}
	return nil
}

func unlockFD(fd uintptr) error {
	var overlapped syscall.Overlapped
	ok, _, err := procUnlockFileEx.Call(fd, 0, 1, 0, uintptr(unsafe.Pointer(&overlapped)))
	if ok == 0 {
		return err
	}
	return nil
}
