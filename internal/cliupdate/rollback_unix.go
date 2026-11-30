//go:build !windows

package cliupdate

import (
	"fmt"
	"os"
	"syscall"
)

// openNoFollow opens p read-only and refuses a final symlink, so the descriptor is the file we vet.
func openNoFollow(p string) (*os.File, error) {
	return os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW, 0) //nolint:gosec // p is the kept binary beside the executable
}

// ownerTrusted accepts a backup owned by the executable's owner, the current user or root.
func ownerTrusted(backup, exe os.FileInfo) error {
	b, ok1 := backup.Sys().(*syscall.Stat_t)
	e, ok2 := exe.Sys().(*syscall.Stat_t)
	if !ok1 || !ok2 {
		return fmt.Errorf("cannot read the owner of the kept binary")
	}
	if b.Uid == e.Uid || int(b.Uid) == os.Geteuid() || b.Uid == 0 {
		return nil
	}
	return fmt.Errorf("the kept binary is owned by uid %d, not by the executable's owner or you", b.Uid)
}
