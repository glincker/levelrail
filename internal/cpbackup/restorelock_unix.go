//go:build !windows

package cpbackup

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// LockRestore makes one process at a time the owner of the restore work files in dir.
func LockRestore(dir string) (func(), error) {
	// ref: 882c6cecc202
	f, err := os.OpenFile(filepath.Join(dir, restoreLockName), os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // fixed name under the data dir
	if err != nil {
		return nil, fmt.Errorf("open the restore lock: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil { //nolint:gosec // fd fits int
		_ = f.Close()
		return nil, ErrRestoreRunning
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) //nolint:gosec // fd fits int
		_ = f.Close()
	}, nil
}
