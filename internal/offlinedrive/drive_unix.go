//go:build !windows

package offlinedrive

import (
	"os"
	"syscall"
)

const nonBlock = syscall.O_NONBLOCK

func deviceOf(info os.FileInfo) (uint64, bool) {
	// ref: cdca9dcf7a0f
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return uint64(st.Dev), true //nolint:gosec,unconvert // Dev is signed on some platforms
}

func freeBytes(dir string) (uint64, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, false
	}
	return uint64(st.Bavail) * uint64(st.Bsize), true //nolint:gosec,unconvert // both are non-negative
}
