//go:build !windows

package vmruntime

import (
	"os"
	"syscall"
)

// LockFile waits for an exclusive advisory lock, which closing f releases.
func LockFile(f *os.File) error {
	// ref: ac1c29a8803e
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX) //nolint:gosec // fd fits int
}

// TryLockFile takes the lock only if nobody holds it.
func TryLockFile(f *os.File) bool {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil //nolint:gosec // fd fits int
}
