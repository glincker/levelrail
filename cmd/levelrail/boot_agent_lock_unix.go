//go:build !windows

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"syscall"
	"time"
)

// agentCALockPoll is how often a waiting boot retries the CA lock.
const agentCALockPoll = 250 * time.Millisecond

// lockAgentCA waits up to wait for any other control plane on this data dir to finish
// creating or migrating the CA, logging once while it waits, so a stuck peer fails boot loudly.
func lockAgentCA(ctx context.Context, logger *slog.Logger, path string, wait time.Duration) (func(), error) {
	// ref: 9febbad917db
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // fixed lock file in the operator data dir
	if err != nil {
		return nil, fmt.Errorf("open agent CA lock: %w", err)
	}
	deadline := time.Now().Add(wait)
	logged := false
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) //nolint:gosec // fd fits int
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			_ = f.Close()
			return nil, fmt.Errorf("lock agent CA: %w", err)
		}
		if !logged {
			logger.Warn("waiting for the agent CA lock, another control plane may be using this data dir",
				slog.String("lock", path), slog.Duration("max_wait", wait))
			logged = true
		}
		if !time.Now().Before(deadline) {
			_ = f.Close()
			return nil, fmt.Errorf("agent CA lock %s still held after %s: is another control plane running on this data dir? (APP_AGENT_CA_LOCK_WAIT)", path, wait)
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, fmt.Errorf("wait for agent CA lock: %w", ctx.Err())
		case <-time.After(agentCALockPoll):
		}
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) //nolint:gosec // fd fits int
		_ = f.Close()
	}, nil
}
