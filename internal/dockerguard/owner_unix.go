//go:build !windows

package dockerguard

import (
	"fmt"
	"os"
	"syscall"
)

// privateDir creates dir as 0700, or checks an existing one is not group
// or world accessible.
func privateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("dockerguard: create socket dir: %w", err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("dockerguard: stat socket dir: %w", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("dockerguard: socket dir %s is %s, want 0700 so only this user can reach the guard", dir, info.Mode().Perm())
	}
	if uid, other := ownedByOtherUser(info); other {
		return fmt.Errorf("dockerguard: socket dir %s is owned by uid %d, not this process", dir, uid)
	}
	return nil
}

// ownedByOtherUser reports the owning uid when info is owned by someone
// other than this process.
func ownedByOtherUser(info os.FileInfo) (uid int, other bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	uid = int(st.Uid)
	return uid, uid != os.Geteuid()
}
