//go:build windows || plan9 || js || wasip1

package sqlite

func lockFD(uintptr) error       { return nil }
func lockSharedFD(uintptr) error { return nil }
func unlockFD(uintptr) error     { return nil }
