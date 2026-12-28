//go:build !windows

package hostactions

import (
	"io/fs"
	"os"
	"syscall"
)

// keepOwner gives the new file the old file's owner.
func keepOwner(f *os.File, info fs.FileInfo) error {
	// ref: 7f97379dd5eb
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return f.Chown(int(st.Uid), int(st.Gid))
	}
	return nil
}
