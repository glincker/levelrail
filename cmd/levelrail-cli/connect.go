package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	connectDefaultRemotePort = 8080
	connectDefaultWait       = 30 * time.Second
)

type connectOptions struct {
	target     string
	remotePort int
	localPort  int
	sshPort    int
	identity   string
	profile    string
	noOpen     bool
	noPair     bool
	wait       time.Duration
	helpOnly   bool
}

// Plain names only: anything else could be read by ssh as an option or by a remote shell.
var (
	connectUserRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,63}$`)
	connectHostRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,252}$|^[0-9A-Fa-f]*:[0-9A-Fa-f:.]*$`)
)

// validateConnectTarget accepts host or user@host and refuses argument and shell injection.
func validateConnectTarget(target string) error {
	user, host, hasUser := strings.Cut(target, "@")
	if !hasUser {
		host, user = user, ""
	}
	if hasUser && !connectUserRe.MatchString(user) {
		return fmt.Errorf("invalid user %q: use letters, digits, dot, dash or underscore, not starting with a dash", user)
	}
	if !connectHostRe.MatchString(host) {
		return fmt.Errorf("invalid host %q: use a hostname or IP address, not starting with a dash", host)
	}
	return nil
}

func parseConnectArgs(prog string, args []string, stderr io.Writer) (connectOptions, error) {
	o := connectOptions{remotePort: connectDefaultRemotePort, wait: connectDefaultWait}
	fs := flag.NewFlagSet(prog+" connect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.IntVar(&o.remotePort, "remote-port", o.remotePort, "dashboard port on the server's loopback")
	fs.IntVar(&o.localPort, "local-port", 0, "local port for the tunnel (default: a free port)")
	fs.IntVar(&o.sshPort, "ssh-port", 0, "ssh port on the server (default: your ssh config)")
	fs.StringVar(&o.identity, "identity", "", "ssh private key file (default: your ssh config)")
	fs.StringVar(&o.profile, "profile", "", "CLI profile to save the login to")
	fs.BoolVar(&o.noOpen, "no-open", false, "print the setup link without opening a browser")
	fs.BoolVar(&o.noPair, "no-pair", false, "only open the tunnel, do not sign the CLI in")
	fs.DurationVar(&o.wait, "wait", o.wait, "how long to wait for the dashboard through the tunnel")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, connectUsage(prog)) }
	var rest []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				o.helpOnly = true
				return o, nil
			}
			return o, fmt.Errorf("parse flags: %w", err)
		}
		if fs.NArg() == 0 {
			break
		}
		rest = append(rest, fs.Arg(0))
		args = fs.Args()[1:]
	}
	if len(rest) != 1 {
		return o, errors.New("expected exactly one target: user@host")
	}
	o.target = rest[0]
	if err := validateConnectTarget(o.target); err != nil {
		return o, err
	}
	for name, p := range map[string]int{"--remote-port": o.remotePort, "--local-port": o.localPort, "--ssh-port": o.sshPort} {
		if p < 0 || p > 65535 || (name == "--remote-port" && p == 0) {
			return o, fmt.Errorf("%s %d is out of range", name, p)
		}
	}
	if strings.HasPrefix(o.identity, "-") || strings.ContainsAny(o.identity, "\n\r\x00") {
		return o, fmt.Errorf("invalid --identity %q", o.identity)
	}
	if o.wait <= 0 {
		return o, errors.New("--wait must be positive")
	}
	return o, nil
}

func connectUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s connect [flags] user@host

Opens an ssh tunnel from a local loopback port to the server's dashboard
(127.0.0.1:8080 on the server), prints the setup link and opens it, then signs
this CLI in through the tunnel with the device flow. Ctrl-C closes the tunnel.
Uses the system ssh, so your ssh config, agent and known hosts apply.

Flags:
  --remote-port N   dashboard port on the server (default 8080)
  --local-port N    local tunnel port (default: a free port; fix it to reuse the saved login)
  --ssh-port N      ssh port (default: your ssh config)
  --identity FILE   ssh private key (default: your ssh config)
  --profile NAME    CLI profile to save the login to
  --no-open         print the setup link, do not open a browser
  --no-pair         only open the tunnel, skip the CLI sign-in
  --wait DUR        how long to wait for the dashboard (default 30s)
`, prog)
}

// connectSSHArgs builds the ssh argv; the target always follows "--" so it can never be an option.
func connectSSHArgs(o connectOptions, localPort int) []string {
	args := []string{"-N", "-o", "ExitOnForwardFailure=yes", "-o", "ServerAliveInterval=30",
		"-L", "127.0.0.1:" + strconv.Itoa(localPort) + ":127.0.0.1:" + strconv.Itoa(o.remotePort)}
	if o.sshPort > 0 {
		args = append(args, "-p", strconv.Itoa(o.sshPort))
	}
	if o.identity != "" {
		args = append(args, "-i", o.identity)
	}
	return append(args, "--", o.target)
}

type tunnelProc interface {
	Wait() error
	Stop()
}

type sshProc struct{ cmd *exec.Cmd }

func (p sshProc) Wait() error { return p.cmd.Wait() }
func (p sshProc) Stop()       { _ = p.cmd.Process.Signal(os.Interrupt) }

// Seams for tests: the ssh process, the readiness probe, the free port, the browser and the sign-in.
var (
	connectStartSSH = func(ctx context.Context, args []string, stderr io.Writer) (tunnelProc, error) {
		cmd := exec.CommandContext(ctx, "ssh", args...) //nolint:gosec // fixed binary, validated target after "--", argv form
		cmd.Stdout, cmd.Stderr = stderr, stderr
		cmd.WaitDelay = 5 * time.Second
		if err := cmd.Start(); err != nil {
			return nil, fmt.Errorf("start ssh: %w", err)
		}
		return sshProc{cmd: cmd}, nil
	}
	connectFreePort = func() (int, error) {
		ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
		if err != nil {
			return 0, fmt.Errorf("find a free local port: %w", err)
		}
		defer func() { _ = ln.Close() }()
		return ln.Addr().(*net.TCPAddr).Port, nil
	}
	connectReady = func(ctx context.Context, base string, exited <-chan struct{}, wait time.Duration) error {
		ctx, cancel := context.WithTimeout(ctx, wait)
		defer cancel()
		for !devHealthy(ctx, base) {
			select {
			case <-ctx.Done():
				return fmt.Errorf("no dashboard at %s after %s", base, wait)
			case <-exited:
				return errors.New("ssh exited before the tunnel was ready")
			case <-time.After(devReadyPoll):
			}
		}
		return nil
	}
	connectOpenBrowser = openBrowser
	connectPair        = func(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
		return runAuthLogin(prog, args, stdout, stderr, lookupEnv, os.Stdin)
	}
)

func runConnectHost(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	o, err := parseConnectArgs(prog, args, stderr)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s connect: %v\n", prog, err)
		return exitUsage
	}
	if o.helpOnly {
		return exitOK
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return connectRun(ctx, prog, o, stdout, stderr, lookupEnv)
}

func connectRun(ctx context.Context, prog string, o connectOptions, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	local := o.localPort
	if local == 0 {
		p, err := connectFreePort()
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s connect: %v\n", prog, err)
			return exitValidation
		}
		local = p
	}
	proc, err := connectStartSSH(ctx, connectSSHArgs(o, local), stderr)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s connect: %v\n", prog, err)
		return exitNetwork
	}
	var waitErr error
	exited := make(chan struct{})
	go func() { waitErr = proc.Wait(); close(exited) }()

	base := "http://127.0.0.1:" + strconv.Itoa(local)
	if err := connectReady(ctx, base, exited, o.wait); err != nil {
		proc.Stop()
		<-exited
		if ctx.Err() != nil {
			return exitOK
		}
		_, _ = fmt.Fprintf(stderr, "%s connect: %v (is the dashboard listening on 127.0.0.1:%d on the server?)\n", prog, err, o.remotePort)
		return exitNetwork
	}
	link := base + "/login"
	_, _ = fmt.Fprintf(stdout, "Tunnel to %s is open.\n  setup link: %s\n  if it asks for a setup token, run \"levelrail setup-token\" on the server\n", o.target, link)
	if !o.noOpen {
		if err := connectOpenBrowser(context.WithoutCancel(ctx), link); err != nil {
			_, _ = fmt.Fprintf(stdout, "open %s in your browser (could not launch one: %v)\n", link, err)
		}
	}
	if !o.noPair {
		pair := []string{"--api-url", base, "--device"}
		if o.profile != "" {
			pair = append(pair, "--profile", o.profile)
		}
		if o.noOpen {
			pair = append(pair, "--open=false")
		}
		if code := connectPair(prog, pair, stdout, stderr, lookupEnv); code != exitOK {
			proc.Stop()
			<-exited
			return code
		}
		_, _ = fmt.Fprintf(stdout, "CLI signed in through the tunnel; later runs need the same tunnel (pass --local-port %d to reuse it).\n", local)
	}
	_, _ = fmt.Fprintln(stdout, "Press Ctrl-C to close the tunnel.")
	select {
	case <-ctx.Done():
		proc.Stop()
		<-exited
		return exitOK
	case <-exited:
	}
	if waitErr != nil {
		_, _ = fmt.Fprintf(stderr, "%s connect: ssh exited: %v\n", prog, waitErr)
		return exitNetwork
	}
	return exitOK
}
