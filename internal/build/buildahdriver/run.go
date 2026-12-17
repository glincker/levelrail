package buildahdriver

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/glincker/levelrail/kit/netguard"
)

// childEnvPrefixes and childEnvNames are the only variables a buildah child inherits, so no control plane secret reaches it.
var (
	childEnvPrefixes = []string{"CONTAINERS_", "STORAGE_", "BUILDAH_"}
	childEnvNames    = map[string]bool{
		"PATH": true, "HOME": true, "USER": true, "LANG": true, "TMPDIR": true,
		"XDG_RUNTIME_DIR": true, "XDG_CONFIG_HOME": true, "XDG_DATA_HOME": true, "DOCKER_HOST": true,
	}
)

func childEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		ok := childEnvNames[name]
		for _, p := range childEnvPrefixes {
			ok = ok || strings.HasPrefix(name, p)
		}
		if ok {
			out = append(out, kv)
		}
	}
	// Exec keeps the last duplicate, so the operator's trust bundle wins when injection is on.
	return append(out, netguard.DefaultTrust.BuildEnv()...)
}

// runProcess runs binary with an explicit argv in its own process group and returns only after it exited.
func runProcess(ctx context.Context, binary string, argv []string, stdout, stderr io.Writer, grace time.Duration) error {
	cmd := exec.CommandContext(ctx, binary, argv...) //nolint:gosec // fixed subcommand argv, never a shell
	cmd.Env = childEnv()
	cmd.SysProcAttr = procAttr()
	cmd.Stdout, cmd.Stderr = stdout, stderr
	var killTimer *time.Timer
	cmd.Cancel = func() error {
		pid := cmd.Process.Pid
		terminateGroup(pid)
		killTimer = time.AfterFunc(grace, func() { killGroup(pid) })
		return nil
	}
	cmd.WaitDelay = grace + 2*time.Second
	if err := cmd.Start(); err != nil {
		return err
	}
	pid := cmd.Process.Pid
	err := cmd.Wait()
	if killTimer != nil {
		killTimer.Stop()
	}
	if ctx.Err() != nil {
		// A leader that exited on SIGTERM can leave children behind.
		killGroup(pid)
	}
	return err
}

// runCapture runs a short read-only probe and returns its trimmed stdout.
func runCapture(ctx context.Context, binary string, argv []string) (string, error) {
	cmd := exec.CommandContext(ctx, binary, argv...) //nolint:gosec // fixed probe argv, never a shell
	cmd.Env = childEnv()
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return strings.TrimSpace(out.String()), nil
}

// archiveArgv copies a built image to a docker-save tar file, tagged so `docker load` restores the name.
func archiveArgv(tag, file string) []string {
	return []string{"push", tag, "docker-archive:" + file + ":" + tag}
}
