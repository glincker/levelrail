//go:build windows

package vmruntime

import (
	"os"

	"golang.org/x/sys/windows"
)

func lockEx(f *os.File, flags uint32) error {
	// ref: e16661bd4a6c
	return windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, &windows.Overlapped{})
}

// LockFile waits for an exclusive lock, which closing f releases.
func LockFile(f *os.File) error { return lockEx(f, windows.LOCKFILE_EXCLUSIVE_LOCK) }

// TryLockFile takes the lock only if nobody holds it.
func TryLockFile(f *os.File) bool {
	return lockEx(f, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY) == nil
}
