//go:build !windows

package diskfree

import (
	"os"
	"syscall"
)

func deviceOf(path string) (uint64, bool) {
	// ref: 68f09111b84f
	fi, err := os.Stat(path)
	if err != nil {
		return 0, false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return uint64(st.Dev), true //nolint:unconvert,gosec // Dev width and sign differ by platform
}
