//go:build unix

package main

import (
	"os"
	"syscall"
)

// trustedLocalFile reports whether path is no link, belongs to root or this user, and only its owner may write it.
func trustedLocalFile(path string) bool {
	// ref: 6d51e1886223
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || fi.Mode().Perm()&0o022 != 0 {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && (st.Uid == 0 || int(st.Uid) == os.Geteuid())
}
