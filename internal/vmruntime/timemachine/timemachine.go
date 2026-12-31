// Package timemachine keeps the VM folder out of Time Machine with a per item exclusion,
// which needs no admin right.
package timemachine

import (
	"context"
	"fmt"
	"strings"
)

const tmutil = "/usr/bin/tmutil"

// Notice is what a person is told when the folder is excluded.
const Notice = "Apps and data inside the VM are now not in Time Machine."

// Runner runs a command on the Mac and returns its output.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Set excludes path from Time Machine, or includes it again.
func Set(ctx context.Context, run Runner, path string, excluded bool) error {
	// ref: 0a3c416738a9
	verb := "removeexclusion"
	if excluded {
		verb = "addexclusion"
	}
	if out, err := run(ctx, tmutil, verb, path); err != nil {
		return fmt.Errorf("tmutil %s: %w: %s", verb, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Excluded reports whether Time Machine skips path.
func Excluded(ctx context.Context, run Runner, path string) (bool, error) {
	out, err := run(ctx, tmutil, "isexcluded", path)
	if err != nil {
		return false, fmt.Errorf("tmutil isexcluded: %w: %s", err, strings.TrimSpace(string(out)))
	}
	switch s := strings.TrimSpace(string(out)); {
	case strings.HasPrefix(s, "[Excluded]"):
		return true, nil
	case strings.HasPrefix(s, "[Included]"):
		return false, nil
	default:
		return false, fmt.Errorf("tmutil isexcluded: unexpected output %q", s)
	}
}
