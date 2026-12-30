//go:build windows || plan9 || js || wasip1

package cache

// File caches are only guarded within one process on these platforms.
func lockFD(uintptr) error   { return nil }
func unlockFD(uintptr) error { return nil }
