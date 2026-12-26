package hostpatch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
)

// Runner runs fixed, absolute-path argv on this host; tests swap in a fake.
type Runner interface {
	// Run never signals the child once started: ctx only bounds read-only simulations.
	Run(ctx context.Context, env []string, name string, args ...string) (output []byte, exitCode int, err error)
	FileExists(path string) bool
	// UnderSystemd reports whether installs can run as a transient unit outside this process's cgroup.
	UnderSystemd() bool
}

// ErrBinaryNotAllowed means a caller asked to run something outside the fixed OS update binaries.
var ErrBinaryNotAllowed = errors.New("not one of the fixed OS update binaries")

func allowedBinary(name string) bool {
	// ref: 2e2d1c97aa11
	switch name {
	case BinAptGet, BinDNF, BinYUM, BinSystemdRun, BinSystemctl, BinJournalctl, BinShutdown:
		return true
	}
	return false
}

// SystemRunner is the Runner over the real host.
type SystemRunner struct{}

// Run implements Runner.
func (SystemRunner) Run(ctx context.Context, env []string, name string, args ...string) ([]byte, int, error) {
	if !allowedBinary(name) {
		return nil, -1, fmt.Errorf("run %s: %w", name, ErrBinaryNotAllowed)
	}
	// Installs pass a ctx with no deadline, so a timeout can never kill dpkg mid-transaction.
	cmd := exec.Command(name, args...) //nolint:gosec,noctx // absolute fixed binary, fixed flags plus validated package specs
	if _, ok := ctx.Deadline(); ok {
		cmd = exec.CommandContext(ctx, name, args...) //nolint:gosec // same fixed argv, read-only simulations only
	}
	cmd.Env = append(ChildEnv(), env...)
	out, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return out, exitErr.ExitCode(), nil
	}
	if err != nil {
		return out, -1, fmt.Errorf("run %s: %w", name, err)
	}
	return out, 0, nil
}

// FileExists implements Runner.
func (SystemRunner) FileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// UnderSystemd implements Runner.
func (r SystemRunner) UnderSystemd() bool {
	return os.Getenv("INVOCATION_ID") != "" && r.FileExists("/run/systemd/system") && r.FileExists(BinSystemdRun) && r.FileExists(BinSystemctl)
}
