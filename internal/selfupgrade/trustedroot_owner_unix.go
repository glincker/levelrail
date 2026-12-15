//go:build unix

package selfupgrade

import (
	"os"
	"syscall"
)

func fileOwnedByRoot(fi os.FileInfo) bool {
	// ref: 625589a44c54
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Uid == 0
}
