//go:build !windows

package main

import (
	"fmt"
	"os"
	"syscall"
)

// lockAgentCA blocks until no other control plane on this data dir is creating or migrating the CA.
func lockAgentCA(path string) (func(), error) {
	// ref: 9febbad917db
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // fixed lock file in the operator data dir
	if err != nil {
		return nil, fmt.Errorf("open agent CA lock: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil { //nolint:gosec // fd fits int
		_ = f.Close()
		return nil, fmt.Errorf("lock agent CA: %w", err)
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) //nolint:gosec // fd fits int
		_ = f.Close()
	}, nil
}
