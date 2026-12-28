package macosrt

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
)

// HostReadiness probes this Mac with read only commands.
func HostReadiness(ctx context.Context) ([]Result, error) {
	// ref: b2ee024af306
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("macosrt: home directory: %w", err)
	}
	return Readiness(ReadinessDeps{
		GOOS: runtime.GOOS, Home: home,
		Output: func(name string, args ...string) (string, error) {
			out, err := exec.CommandContext(ctx, name, args...).Output() //nolint:gosec // fixed read only commands from Readiness
			return string(out), err
		},
		Exists: func(path string) bool { _, err := os.Stat(path); return err == nil },
	}), nil
}
