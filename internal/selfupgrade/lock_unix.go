//go:build !windows

package selfupgrade

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

const lockName = "self-upgrade.lock"

// Lock makes one process at a time the upgrade owner. The journal check alone
// leaves a gap in which two upgrades share one download directory.
func Lock(dataDir string) (func(), error) {
	// ref: 86178e3f233b
	f, err := os.OpenFile(filepath.Join(dataDir, lockName), os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // fixed name under the data dir
	if err != nil {
		return nil, fmt.Errorf("open the upgrade lock: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil { //nolint:gosec // fd fits int
		_ = f.Close()
		return nil, ErrBusy
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) //nolint:gosec // fd fits int
		_ = f.Close()
	}, nil
}
