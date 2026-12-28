//go:build !windows

package hostconfig

import (
	"io/fs"
	"syscall"
)

func fileOwner(info fs.FileInfo) *Owner {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	return &Owner{UID: int(st.Uid), GID: int(st.Gid)}
}
