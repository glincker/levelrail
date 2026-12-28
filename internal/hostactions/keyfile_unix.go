//go:build !windows

package hostactions

import (
	"os"
	"path/filepath"
	"syscall"
)

// KeyFileTrusted implements Host with the StrictModes rule: the file and its folders up to the
// home directory belong to root or the account, and no one else can write to them.
func (System) KeyFileTrusted(path string, uid int) bool {
	// ref: 319ec5f2d7b1
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	home, err := filepath.EvalSymlinks(filepath.Dir(filepath.Dir(path)))
	if err != nil {
		return false
	}
	for p := resolved; ; p = filepath.Dir(p) {
		info, err := os.Stat(p)
		if err != nil {
			return false
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || (st.Uid != 0 && int(st.Uid) != uid) || info.Mode().Perm()&0o022 != 0 {
			return false
		}
		if p == home || p == "/" {
			return true
		}
	}
}
