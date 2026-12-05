//go:build darwin

package vmruntime

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// Inode and birth time survive remounts and reboots, which macOS device numbers need not.
func fileIdentity(fi os.FileInfo) (string, error) {
	// ref: faede994406b
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return "", errors.New("no file identity available")
	}
	return fmt.Sprintf("%d:%d.%d", st.Ino, st.Birthtimespec.Sec, st.Birthtimespec.Nsec), nil
}
