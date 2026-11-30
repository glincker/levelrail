//go:build !windows

package agent

import (
	"errors"
	"fmt"
	"os"
)

// syncDir fsyncs dir so a completed rename survives power loss.
func syncDir(dir string) error {
	d, err := os.Open(dir) //nolint:gosec // the identity file's own directory
	if err != nil {
		return fmt.Errorf("agent: open identity dir for fsync: %w", err)
	}
	defer func() { _ = d.Close() }()
	if err := d.Sync(); err != nil && !errors.Is(err, os.ErrInvalid) {
		return fmt.Errorf("agent: fsync identity dir: %w", err)
	}
	return nil
}
