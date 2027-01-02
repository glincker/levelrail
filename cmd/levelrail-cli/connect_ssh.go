package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	envSSHRemotePort = "APP_CONNECT_SSH_REMOTE_PORT"
	envSSHWait       = "APP_CONNECT_SSH_WAIT"
	defSSHRemotePort = 8080
	defSSHWait       = 2 * time.Minute
	sshPortBase      = 41000
	sshPortSpan      = 2000
	sshPollEvery     = 200 * time.Millisecond
)

// sshHostRe allows user@host, an alias or an address, never something ssh would read as an option.
var sshHostRe = regexp.MustCompile(`^([A-Za-z0-9_][A-Za-z0-9_.-]*@)?(\[[0-9A-Fa-f:]+\]|[A-Za-z0-9_][A-Za-z0-9_.-]*)$`)

// sshCommand is a var so tests run a fake ssh.
var sshCommand = func(ctx context.Context, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, "ssh", args...) //nolint:gosec // system ssh, host checked by sshHostRe
}

func sshArgs(host string, local, remote int, interactive bool) []string {
	// ref: 3a445280d405
	args := []string{"-N", "-T",
		"-o", "ExitOnForwardFailure=yes",
		// A person is asked about an unknown host key, whatever their config says.
		"-o", "StrictHostKeyChecking=ask",
		"-o", "ForwardAgent=no", "-o", "ForwardX11=no",
		"-o", "ControlMaster=no", "-o", "ControlPath=none",
		"-L", fmt.Sprintf("127.0.0.1:%d:127.0.0.1:%d", local, remote)}
	if !interactive {
		args = append(args, "-o", "BatchMode=yes")
	}
	return append(args, "--", host)
}

// sshLocalPort keeps one port per host so a saved sign-in keeps its address, else any free one.
func sshLocalPort(host string) (int, error) {
	h := fnv.New32a()
	_, _ = h.Write([]byte(host))
	var lc net.ListenConfig
	for _, port := range []int{sshPortBase + int(h.Sum32()%sshPortSpan), 0} {
		l, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			continue
		}
		addr, ok := l.Addr().(*net.TCPAddr)
		if err := l.Close(); err != nil || !ok {
			return 0, errors.New("could not reserve a local port")
		}
		return addr.Port, nil
	}
	return 0, errors.New("no free local port")
}

var profileUnsafe = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)

func sshProfile(host string) string {
	return apiclient.SSHProfilePrefix + profileUnsafe.ReplaceAllString(host, "-")
}

// sshProfileUsable refuses a profile holding a sign-in for a server that is not behind loopback,
// so that sign-in is never sent through the tunnel to another machine.
func sshProfileUsable(savedURL string) bool {
	if savedURL == "" {
		return true
	}
	u, err := url.Parse(savedURL)
	return err == nil && isLoopbackName(u.Hostname())
}

// openTunnel returns once the local port answers. The channel reports when ssh ends.
func openTunnel(ctx context.Context, host string, local, remote int, interactive bool, wait time.Duration, stderr io.Writer) (<-chan error, error) {
	cmd := sshCommand(ctx, sshArgs(host, local, remote, interactive)...)
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start ssh: %w", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	deadline := time.After(wait)
	var dialer net.Dialer
	for {
		conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(local)))
		if err == nil {
			_ = conn.Close()
			// An answer proves nothing by itself: another program may have taken the port.
			select {
			case werr := <-exited:
				return nil, fmt.Errorf("ssh ended before the tunnel opened (%w). Check that `ssh %s` works by itself", werr, host)
			default:
			}
			if herr := apiclient.CheckSSHForward(ctx, strconv.Itoa(local), cmd.Process.Pid); herr != nil {
				_ = cmd.Process.Kill()
				return nil, herr
			}
			return exited, nil
		}
		select {
		case err := <-exited:
			return nil, fmt.Errorf("ssh ended before the tunnel opened (%w). Check that `ssh %s` works by itself", err, host)
		case <-deadline:
			_ = cmd.Process.Kill()
			return nil, fmt.Errorf("the tunnel to %s did not open within %s", host, wait)
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(sshPollEvery):
		}
	}
}

// runConnectSSH is "connect --ssh": a tunnel over the person's own ssh, then the normal sign-in.
func runConnectSSH(prog, host string, o connectOptions, access string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	if !sshHostRe.MatchString(host) {
		return usageError(stderr, prog, fmt.Sprintf("%q is not a host name; use user@host or a name from your ssh config", host))
	}
	if o.profile == "" {
		o.profile = sshProfile(host)
	}
	saved, _ := readCredentialsFile(prog, o.profile)
	if !sshProfileUsable(strings.TrimSpace(saved.APIURL)) {
		return reportError(stdout, stderr, o.jsonOut, newValidationError("profile %q is signed in to %s, pick another with --profile", o.profile, apiclient.ShownURL(saved.APIURL)))
	}
	local, err := sshLocalPort(host)
	if err != nil {
		return reportError(stdout, stderr, o.jsonOut, err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	o.interactive = stdinIsTerminal()
	o.url = "http://127.0.0.1:" + strconv.Itoa(local)
	remote := envInt(lookupEnv, envSSHRemotePort, defSSHRemotePort)
	exited, err := openTunnel(ctx, host, local, remote, o.interactive, durationEnv(lookupEnv, envSSHWait, defSSHWait), stderr)
	if err != nil {
		return reportError(stdout, stderr, o.jsonOut, err)
	}
	if err := confirmConnection(prog, o, bufio.NewReader(stdin), stderr); err != nil {
		return reportError(stdout, stderr, o.jsonOut, err)
	}
	format, err := resolveOutputFormat(o.jsonOut, "")
	if err != nil {
		return reportError(stdout, stderr, o.jsonOut, err)
	}
	if code := runAuthLoginDevice(prog, o.url, o.profile, o.clientName, access, o.reauth, false, stdout, stderr, lookupEnv, outputFlags{Format: format}, o.jsonOut); code != exitOK {
		return code
	}
	if err := markSSHProfile(prog, o.profile); err != nil {
		return reportError(stdout, stderr, o.jsonOut, fmt.Errorf("mark profile %q as an ssh sign-in: %w", o.profile, err))
	}
	_, _ = fmt.Fprintf(stderr, "Connected. Dashboard: %s, commands: %s --profile %s. The tunnel stays open until Control C.\n", o.url, prog, o.profile)
	select {
	case <-ctx.Done():
		return exitOK
	case err := <-exited:
		return reportError(stdout, stderr, o.jsonOut, fmt.Errorf("the tunnel closed, run the command again: %w", err))
	}
}
