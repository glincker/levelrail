//go:build !darwin && !windows

package vmruntime

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

func fileIdentity(fi os.FileInfo) (string, error) {
	// ref: cc4879e579e7
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return "", errors.New("no file identity available")
	}
	return fmt.Sprintf("%d:%d", st.Dev, st.Ino), nil
}
