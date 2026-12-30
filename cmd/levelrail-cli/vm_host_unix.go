//go:build !windows

package main

import (
	"os"
	"syscall"
)

// syncFile is a plain fsync, the nearest thing to the guest's sync. File.Sync on macOS also flushes
// the drive's cache, which the guest does not.
func syncFile(f *os.File) error {
	// ref: 0f3ecf408287
	return syscall.Fsync(int(f.Fd())) //nolint:gosec,wrapcheck // a file descriptor always fits an int
}

// diskBytes is what a sparse file takes on disk, 0 when unknown.
func diskBytes(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0
	}
	const blockBytes = 512
	return int64(st.Blocks) * blockBytes //nolint:unconvert // the field is narrower on some systems
}
