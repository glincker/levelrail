package offlinedrive

import (
	"os"

	"golang.org/x/sys/unix"
)

// dropCache makes the read-back come from the drive rather than from memory.
func dropCache(f *os.File) {
	// ref: 46ff2cec4fbf
	_ = unix.Fadvise(int(f.Fd()), 0, 0, unix.FADV_DONTNEED) //nolint:gosec // fd fits an int
}
