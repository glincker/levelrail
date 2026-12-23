package kodriver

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

// childEnvNames and childEnvPrefixes are the only variables a ko child inherits, so no control plane secret reaches it.
// A proxy URL with credentials stays out too, see carriesProxyCredentials.
var (
	childEnvPrefixes = []string{"XDG_"}
	childEnvNames    = map[string]bool{
		"PATH": true, "HOME": true, "USER": true, "LANG": true, "TMPDIR": true,
		"GOPATH": true, "GOCACHE": true, "GOMODCACHE": true, "GOPROXY": true, "GONOPROXY": true,
		"GONOSUMDB": true, "GOSUMDB": true, "GOPRIVATE": true, "GOTOOLCHAIN": true, "GOROOT": true, "GOENV": true,
		"GOMAXPROCS": true, "CGO_ENABLED": true, "SSL_CERT_FILE": true, "SSL_CERT_DIR": true,
		"HTTP_PROXY": true, "HTTPS_PROXY": true, "NO_PROXY": true, "http_proxy": true, "https_proxy": true, "no_proxy": true,
	}
)

// carriesProxyCredentials looks for userinfo by its separator, so a URL without a scheme or one that
// does not parse is caught as well.
func carriesProxyCredentials(name, value string) bool {
	switch strings.ToUpper(name) {
	case "HTTP_PROXY", "HTTPS_PROXY":
		return strings.Contains(value, "@")
	}
	return false
}

// childEnv drops GOFLAGS on purpose: a flag such as -toolexec would run a program on the node.
func childEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		name, value, _ := strings.Cut(kv, "=")
		ok := childEnvNames[name]
		for _, p := range childEnvPrefixes {
			ok = ok || strings.HasPrefix(name, p)
		}
		if ok && !carriesProxyCredentials(name, value) {
			out = append(out, kv)
		}
	}
	// Exec keeps the last duplicate, so the operator's trust bundle wins when injection is on.
	return append(out, netguard.DefaultTrust.BuildEnv()...)
}

// runProcess runs binary in dir with an explicit argv in its own process group and returns only after it exited.
func runProcess(ctx context.Context, binary, dir string, env, argv []string, stdout, stderr io.Writer, grace time.Duration) error {
	cmd := exec.CommandContext(ctx, binary, argv...) //nolint:gosec // fixed subcommand argv, never a shell
	cmd.Dir = dir
	cmd.Env = env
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

// goOnPath reports whether the Go toolchain ko compiles with can be found.
func goOnPath() (string, error) { return exec.LookPath("go") }
