//go:build !windows

package hostconfig

import (
	"io/fs"
	"syscall"
)

func fileOwner(info fs.FileInfo) *Owner {
	// ref: 230d886e5ad9
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	return &Owner{UID: int(st.Uid), GID: int(st.Gid)}
}
