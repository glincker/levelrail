package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/fsacl"
	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/macosrt"
)

const (
	devReadyTimeout   = 90 * time.Second
	devReadyPoll      = 500 * time.Millisecond
	devStopTimeout    = 40 * time.Second
	devChildGrace     = 30 * time.Second
	devRestartExit    = 75
	devLogFileName    = "control-plane.log"
	devLogTailLines   = 20
	devStopFileName   = "stop.request"
	envDevDataDir     = "APP_DEV_DATA_DIR"
	envDevControlPlan = "APP_DEV_CONTROL_PLANE_BIN"
)

type devOptions struct {
	sub       string
	port      int
	httpPort  int
	httpsPort int
	dataDir   string
	noOpen    bool
	reset     bool
	// freshEngine accepts an engine that does not hold the data.
	freshEngine bool
	bin         string
	image       string
	jsonOut     bool
	helpOnly    bool
	user        string
	ttl         time.Duration
}

func parseDevArgs(prog string, args []string, stderr io.Writer) (devOptions, error) {
	var o devOptions
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		o.sub, args = args[0], args[1:]
	}
	switch o.sub {
	case "", "start", "stop", "status", "login", "login-link", "reset-password":
	default:
		return o, fmt.Errorf("unknown dev command %q (use stop, status, login, login-link or reset-password)", o.sub)
	}
	fs := flag.NewFlagSet(prog+" dev", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.IntVar(&o.port, "port", 0, "dashboard port on 127.0.0.1 (default: the saved port, else 8080 or the next free one)")
	fs.IntVar(&o.httpPort, "http-port", 0, "app HTTP port on 127.0.0.1 (default: the saved port, else 80 or a free one)")
	fs.IntVar(&o.httpsPort, "https-port", 0, "app HTTPS port on 127.0.0.1 (default: the saved port, else 443 or a free one)")
	fs.StringVar(&o.dataDir, "data-dir", "", "where the local instance keeps its data (default: a per-user directory, env "+envDevDataDir+")")
	fs.BoolVar(&o.noOpen, "no-open", false, "do not open the dashboard in a browser")
	fs.BoolVar(&o.reset, "reset", false, "delete the local instance's data and start fresh")
	fs.BoolVar(&o.freshEngine, "fresh-engine", false, "start empty on an engine that does not hold this instance's data")
	fs.StringVar(&o.bin, "bin", "", "control plane binary to run (default: next to this binary, then PATH, env "+envDevControlPlan+")")
	fs.StringVar(&o.image, "image", "", "run this server image in Docker instead of a binary, macOS and Windows (default without a binary: the image of this CLI's version, env "+envDevImage+")")
	fs.BoolVar(&o.jsonOut, "json", false, "status, login, login-link and reset-password: print the result as JSON")
	fs.StringVar(&o.user, "user", "", "login-link and reset-password: account email or user id")
	fs.DurationVar(&o.ttl, "ttl", 0, "login-link: how long the link stays usable (at most 15m)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, devUsage(prog)) }
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			o.helpOnly = true
			return o, nil
		}
		return o, fmt.Errorf("parse flags: %w", err)
	}
	if fs.NArg() > 0 {
		return o, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	for name, p := range map[string]int{"--port": o.port, "--http-port": o.httpPort, "--https-port": o.httpsPort} {
		if p < 0 || p > localmode.MaxPort {
			return o, fmt.Errorf("%s %d is out of range", name, p)
		}
	}
	return o, nil
}

func devUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s dev [flags]       run a private instance on this machine, open its dashboard
  %[1]s dev status        show whether it is running and where
  %[1]s dev stop          shut it down
  %[1]s dev login         save a short lived API token as profile "this-mac"
  %[1]s dev login-link    print a single-use sign-in link for the local dashboard
  %[1]s dev reset-password  reset a local account password and save it in the data directory

Runs the control plane bound to 127.0.0.1 with its own data directory, generates
an admin sign-in (printed once, kept in the data directory with mode 0600) and
serves deployed apps at <app>.localhost over plain http. Needs Docker running.
Ctrl-C stops it cleanly.

On macOS and Windows, when no control plane binary is found, it runs the published
server image of this CLI's version in Docker instead and keeps the data in a Docker volume.

The first start checks which ports are free, shows who holds the others and lets you
choose; the choice is saved. Change it later with "%[1]s ports set --runtime dev".

Flags:
  --port N          dashboard port (default: saved, else 8080 or the next free port)
  --http-port N     app HTTP port (default: saved, else 80 or a free port)
  --https-port N    app HTTPS port (default: saved, else 443 or a free port)
  --data-dir DIR    data directory (default: per-user, env %[2]s)
  --no-open         do not open the dashboard in a browser
  --reset           delete the local instance's data first
  --fresh-engine    start empty on an engine that does not hold this instance's data
  --bin PATH        control plane binary (default: next to this binary, then PATH, env %[3]s)
  --image REF       run this server image in Docker (macOS and Windows, env %[4]s)
  --json            status, login, login-link and reset-password: print JSON
  --user EMAIL      login-link: account to sign in as (default: the setup admin)
                    reset-password: account to reset (default: the saved one, else admin)
  --ttl DURATION    login-link: lifetime, at most 15m (default: the server setting)
`, prog, envDevDataDir, envDevControlPlan, envDevImage)
}

func defaultDevDataDir(prog string, lookupEnv func(string) (string, bool)) (string, error) {
	if v, ok := lookupEnv(envDevDataDir); ok && strings.TrimSpace(v) != "" {
		return filepath.Abs(v)
	}
	stem := strings.TrimSuffix(strings.TrimSuffix(filepath.Base(prog), ".exe"), "-cli")
	if x, ok := lookupEnv("XDG_DATA_HOME"); ok && strings.TrimSpace(x) != "" {
		return filepath.Join(x, stem+"-dev"), nil
	}
	home, ok := lookupEnv("HOME")
	if !ok || strings.TrimSpace(home) == "" {
		var err error
		if home, err = os.UserHomeDir(); err != nil {
			return "", fmt.Errorf("find home directory: %w", err)
		}
	}
	return filepath.Join(home, ".local", "share", stem+"-dev"), nil
}

// errNoControlPlane means nothing was asked for by name and no binary is installed.
var errNoControlPlane = errors.New("control plane binary not found")

// controlPlaneBinary finds the control plane executable: explicit setting, then beside the CLI, then PATH.
func controlPlaneBinary(prog, flagBin string, lookupEnv func(string) (string, bool), self string, exists func(string) bool, lookPath func(string) (string, error)) (string, error) {
	explicit := strings.TrimSpace(flagBin)
	if v, ok := lookupEnv(envDevControlPlan); explicit == "" && ok {
		explicit = strings.TrimSpace(v)
	}
	if explicit != "" {
		if !exists(explicit) {
			return "", fmt.Errorf("control plane binary %q does not exist", explicit)
		}
		return explicit, nil
	}
	stem := strings.TrimSuffix(strings.TrimSuffix(filepath.Base(prog), ".exe"), "-cli")
	name := stem
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if self != "" {
		if p := filepath.Join(filepath.Dir(self), name); exists(p) {
			return p, nil
		}
	}
	if p, err := lookPath(name); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("%w: %q is not next to %s or on PATH; install it or pass --bin", errNoControlPlane, name, prog)
}

type devEnvConfig struct {
	DataDir    string
	Ports      localmode.Ports
	Admin      localmode.Admin
	DockerSock string
}

// engineHost keeps a full host URL (npipe, tcp) and treats a bare path as a unix socket.
func engineHost(sock string) string {
	if strings.Contains(sock, "://") {
		return sock
	}
	return "unix://" + sock
}

// envNameKey folds a variable name the way the OS compares it: Windows ignores case.
func envNameKey(name string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(name)
	}
	return name
}

// devChildEnv layers the local-instance settings over base and drops settings that would defeat them.
func devChildEnv(base []string, c devEnvConfig) []string {
	drop := map[string]bool{
		"APP_DEV_MODE": true, "APP_PUBLIC_HOST": true, "APP_DASHBOARD_URL": true, "APP_ALLOW_INSECURE_LOGIN": true,
		"APP_HTTP_ADDR": true, "APP_INGRESS_HTTP_ADDR": true, "APP_INGRESS_HTTPS_ADDR": true, "APP_DATA_DIR": true,
		"APP_ADMIN_USERNAME": true, "APP_ADMIN_PASSWORD": true, "APP_INGRESS_HTTP_REDIRECT": true, "APP_AGENT_ADDR": true,
		localmode.EnvEnabled: true, localmode.EnvSupervised: true, "APP_CONTAINER_RUNTIME_SOCKET": true,
	}
	out := make([]string, 0, len(base)+12)
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if !drop[envNameKey(k)] {
			out = append(out, kv)
		}
	}
	if c.Admin.Password != "" {
		out = append(out, "APP_ADMIN_USERNAME="+c.Admin.Username, "APP_ADMIN_PASSWORD="+c.Admin.Password)
	}
	loop := func(port int) string { return "127.0.0.1:" + strconv.Itoa(port) }
	return append(out,
		localmode.EnvEnabled+"=1",
		localmode.EnvSupervised+"=1",
		"APP_DATA_DIR="+c.DataDir,
		"APP_HTTP_ADDR="+loop(c.Ports.Dashboard),
		"APP_INGRESS_HTTP_ADDR="+loop(c.Ports.HTTP),
		"APP_INGRESS_HTTPS_ADDR="+loop(c.Ports.HTTPS),
		"APP_AGENT_ADDR="+loop(c.Ports.Agent),
		"APP_INGRESS_HTTP_REDIRECT=false",
		"APP_PUBLIC_HOST=localhost",
		"APP_ALLOW_INSECURE_LOGIN=true",
		"APP_CONTAINER_RUNTIME_SOCKET="+engineHost(c.DockerSock),
	)
}

func runDev(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	o, err := parseDevArgs(prog, args, stderr)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s dev: %v\n", prog, err)
		return exitUsage
	}
	if o.helpOnly {
		return exitOK
	}
	if o.dataDir == "" {
		if o.dataDir, err = defaultDevDataDir(prog, lookupEnv); err != nil {
			_, _ = fmt.Fprintf(stderr, "%s dev: %v\n", prog, err)
			return exitValidation
		}
		if o.sub == "stop" || o.sub == "status" || o.sub == "login" || o.sub == "login-link" || o.sub == "reset-password" {
			if dir, ok := followCustomDevDir(o.dataDir); ok {
				o.dataDir = dir
			}
		}
	}
	if rootGuard(stderr, prog, "dev", []string{cmp.Or(o.sub, "start")}, o.dataDir) {
		return exitUsage
	}
	switch sub := o.sub; sub {
	case "stop":
		return devStop(prog, o, stdout, stderr)
	case "status":
		return devStatus(prog, o, stdout, stderr)
	case "login":
		return devLogin(prog, o, stdout, stderr, lookupEnv)
	case "login-link":
		return devLoginLink(prog, o, stdout, stderr, lookupEnv)
	case "reset-password":
		return devResetPassword(prog, o, stdout, stderr, lookupEnv)
	}
	return devStart(prog, o, stdout, stderr, lookupEnv)
}

func devStart(prog string, o devOptions, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if st, ok, _ := localmode.ReadState(o.dataDir); ok && supervisorAlive(st) {
		_, _ = fmt.Fprintf(stderr, "%s dev: already running (pid %d) at %s; use \"%s dev stop\" first\n", prog, st.PID, st.Dashboard, prog)
		return exitValidation
	}
	sock, err := localmode.DetectDocker(localmode.RealDockerEnv(runtime.GOOS))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s dev: %v%s\n", prog, err, devNoDockerHint(prog, runtime.GOOS, err, lookupEnv))
		return exitValidation
	}
	if small := engineSizeWarning(context.Background(), sock, lookupEnv); small != "" {
		_, _ = fmt.Fprintln(stderr, small)
	}
	bin, box, err := devServerFor(prog, o, sock, stdout, lookupEnv)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s dev: %v\n", prog, err)
		return exitValidation
	}
	// Read before a reset wipes the folder, so the chosen ports survive it.
	ports, err := hostPorts.startPorts(context.Background(), o, stdout, lookupEnv)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s dev: %v\n", prog, err)
		return exitValidation
	}
	if o.reset {
		if err := box.wipe(context.Background(), o.dataDir); err != nil {
			_, _ = fmt.Fprintf(stderr, "%s dev: reset: %v\n", prog, err)
			return exitValidation
		}
	}
	if err := localmode.MakeDataDir(o.dataDir, fsacl.ProtectLocal); err != nil {
		_, _ = fmt.Fprintf(stderr, "%s dev: create data directory: %v\n", prog, err)
		return exitValidation
	}
	if def, derr := defaultDevDataDir(prog, lookupEnv); derr == nil {
		if err := recordCustomDevDir(def, o.dataDir); err != nil {
			_, _ = fmt.Fprintf(stderr, "%s dev: warning: could not record data dir for stop: %v\n", prog, err)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, halt := context.WithCancel(ctx)
	defer halt()
	sup := &devSupervisor{halt: halt, prog: prog, opts: o, bin: bin, box: box, sock: sock, ports: ports, probe: hostPorts.probe, stdout: stdout, stderr: stderr, lookupEnv: lookupEnv}
	sup.engineAnswered = strings.HasPrefix(engineHost(sock), "unix://") && localmode.PingEngine(ctx, sock) == nil
	return sup.run(ctx)
}

// devNoDockerHint offers the VM on macOS, which needs no Docker install.
func devNoDockerHint(prog, goos string, err error, lookupEnv func(string) (string, bool)) string {
	if goos != "darwin" || !errors.Is(err, localmode.ErrDockerUnreachable) {
		return ""
	}
	return "\n" + macosrt.RemoteHint() + "\nOr run it without Docker in a private VM: " + vmCommand(prog, "init", lookupEnv)
}

type devSupervisor struct {
	prog           string
	opts           devOptions
	bin, sock      string
	box            *devContainer // set when the server runs in Docker instead of from bin
	ports          localmode.Ports
	probe          func(ctx context.Context, port int) localmode.PortState
	change         *portSwitch
	halt           context.CancelFunc // ends the run on a stop request file
	stdout, stderr io.Writer
	lookupEnv      func(string) (string, bool)
	engineAnswered bool // the engine answered when the run began
}

func (s *devSupervisor) run(ctx context.Context) int {
	first := true
	localmode.ClearPortExchange(s.opts.dataDir)
	takeStopRequest(s.opts.dataDir) // drop a stale one
	for {
		// Only instances that already have a generated admin keep it; new ones use the setup link.
		admin, _, err := localmode.LoadAdmin(s.opts.dataDir)
		if err == nil {
			err = localmode.MarkInstance(s.opts.dataDir)
		}
		if err != nil {
			_, _ = fmt.Fprintf(s.stderr, "%s dev: %v\n", s.prog, err)
			return exitValidation
		}
		if err := localmode.SavePorts(s.opts.dataDir, s.ports); err != nil {
			_, _ = fmt.Fprintf(s.stderr, "%s dev: %v\n", s.prog, err)
			return exitValidation
		}
		code, restart := s.runOnce(ctx, admin, first)
		first = false
		if !restart {
			s.finishSwitch(false, "the instance stopped before the change finished")
			localmode.ClearState(s.opts.dataDir)
			return code
		}
		if localmode.ResetRequested(s.opts.dataDir) {
			_, _ = fmt.Fprintln(s.stdout, "reset requested from the dashboard: wiping local data")
			if err := s.box.wipe(context.WithoutCancel(ctx), s.opts.dataDir); err != nil {
				_, _ = fmt.Fprintf(s.stderr, "%s dev: reset: %v\n", s.prog, err)
				return exitValidation
			}
		}
		if err := os.MkdirAll(s.opts.dataDir, 0o750); err != nil {
			_, _ = fmt.Fprintf(s.stderr, "%s dev: %v\n", s.prog, err)
			return exitValidation
		}
		s.applySwitch(ctx)
	}
}

// runOnce runs one control plane process; restart is true when it exited asking to be relaunched.
func (s *devSupervisor) runOnce(ctx context.Context, admin localmode.Admin, first bool) (code int, restart bool) {
	logPath := filepath.Join(s.opts.dataDir, devLogFileName)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // path is under the operator's own data dir
	if err != nil {
		_, _ = fmt.Fprintf(s.stderr, "%s dev: open log: %v\n", s.prog, err)
		return exitValidation, false
	}
	defer func() { _ = logFile.Close() }()

	url := localmode.DashboardURL(s.ports.Dashboard)
	st := localmode.State{PID: os.Getpid(), DataDir: s.opts.dataDir, Dashboard: url, HTTPPort: s.ports.HTTP, HTTPSPort: s.ports.HTTPS, PortChange: true}
	if s.box != nil {
		defer func() {
			if err := s.box.finish(ctx, s.opts.dataDir); err != nil {
				_, _ = fmt.Fprintf(s.stderr, "%s dev: warning: could not clean up containers: %v\n", s.prog, err)
			}
		}()
	}
	cmd, err := s.devServerCommand(ctx, admin, &st)
	if err != nil {
		if ctx.Err() != nil {
			return exitOK, false
		}
		_, _ = fmt.Fprintf(s.stderr, "%s dev: %v\n", s.prog, err)
		return exitNetwork, s.switchFailed(err)
	}
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.SysProcAttr = childProcAttr()
	cmd.WaitDelay = devChildGrace
	if err := cmd.Start(); err != nil {
		_, _ = fmt.Fprintf(s.stderr, "%s dev: start control plane: %v\n", s.prog, err)
		return exitNetwork, s.switchFailed(err)
	}
	if err := superviseChild(cmd.Process.Pid); err != nil {
		_, _ = fmt.Fprintf(s.stderr, "%s dev: warning: a killed supervisor may leave the control plane running: %v\n", s.prog, err)
	}
	var waitErr error
	exited := make(chan struct{})
	go func() { waitErr = cmd.Wait(); close(exited) }()

	if err := waitDevReady(ctx, url, exited); err != nil {
		if ctx.Err() == nil {
			_, _ = fmt.Fprintf(s.stderr, "%s dev: control plane did not become ready: %v\n%s\nfull log: %s\n", s.prog, err, tailFile(logPath, devLogTailLines), logPath)
			stopChild(cmd, exited)
			return exitNetwork, s.switchFailed(err)
		}
		<-exited
		return exitOK, false
	}
	st.Started = time.Now().UTC()
	if s.box == nil {
		st.ChildPID = cmd.Process.Pid
	}
	if err := localmode.WriteState(st); err != nil {
		_, _ = fmt.Fprintf(s.stderr, "%s dev: %v\n", s.prog, err)
	}
	// A stopped or restarting control plane no longer vouches for its port.
	defer func() {
		st.ChildPID, st.PublisherID = 0, ""
		if err := localmode.WriteState(st); err != nil {
			_, _ = fmt.Fprintf(s.stderr, "%s dev: %v\n", s.prog, err)
		}
	}()
	switched := s.change != nil
	s.finishSwitch(true, "")
	setupURL := devSetupLink(ctx, st)
	if first || switched || setupURL != "" {
		printDevSummary(s.stdout, s.prog, st, admin, setupURL, logPath)
	}
	if first && !s.opts.noOpen {
		target := url + "/login"
		if setupURL != "" {
			target = setupURL
		}
		if err := openBrowser(context.WithoutCancel(ctx), target); err != nil {
			_, _ = fmt.Fprintf(s.stdout, "open %s in your browser (could not launch one: %v)\n", url, err)
		}
	}

	if s.waitForExit(ctx, cmd, exited) {
		return exitOK, true
	}
	werr := waitErr
	if ctx.Err() != nil {
		_, _ = fmt.Fprintln(s.stdout, "stopped")
		return exitOK, false
	}
	if s.waitForEngine(ctx) {
		return exitOK, true
	}
	if ctx.Err() != nil {
		return exitOK, false
	}
	var ee *exec.ExitError
	if errors.As(werr, &ee) && ee.ExitCode() == devRestartExit {
		return exitOK, true
	}
	_, _ = fmt.Fprintf(s.stderr, "%s dev: control plane exited: %v\n%s\nfull log: %s\n", s.prog, werr, tailFile(logPath, devLogTailLines), logPath)
	return exitNetwork, false
}

// waitForExit blocks while the control plane runs; true means it was stopped to change ports.
func (s *devSupervisor) waitForExit(ctx context.Context, cmd *exec.Cmd, exited <-chan struct{}) bool {
	tick := time.NewTicker(devReadyPoll)
	defer tick.Stop()
	for {
		select {
		case <-exited:
			return false
		case <-tick.C:
		}
		if ctx.Err() != nil {
			continue
		}
		if takeStopRequest(s.opts.dataDir) {
			s.halt()
			continue
		}
		if req, ok := localmode.TakePortRequest(s.opts.dataDir); ok {
			s.change = &portSwitch{id: req.ID, old: s.ports, next: req.Ports}
			_, _ = fmt.Fprintln(s.stdout, "port change requested: restarting")
			stopChild(cmd, exited)
			return true
		}
	}
}

func printDevSummary(w io.Writer, prog string, st localmode.State, a localmode.Admin, setupURL, logPath string) {
	_, _ = fmt.Fprintf(w, "\nLocal instance is running.\n  dashboard:  %s\n  data dir:   %s\n  apps:       %s (plain http on loopback)\n  log:        %s\n",
		st.Dashboard, st.DataDir, localmode.AppURL("<app>.localhost", st.HTTPPort), logPath)
	if st.Container != "" {
		_, _ = fmt.Fprintf(w, "  container:  %s (its data is in a Docker volume, deleted by --reset)\n", st.Container)
	}
	_, _ = fmt.Fprintf(w, "  %s\n", devSignInLine(st.DataDir, a, setupURL))
	_, _ = fmt.Fprintf(w, "\nPress Ctrl-C to stop, or run \"%s dev stop\" from another terminal.\n", prog)
}

// devSignInLine says how to get in: the setup link, the old generated admin, or the account already made.
func devSignInLine(dataDir string, a localmode.Admin, setupURL string) string {
	switch {
	case a.Password != "":
		return fmt.Sprintf("sign in:    %s, password in %s", a.Username, localmode.AdminFilePath(dataDir))
	case setupURL != "":
		return "set up:     " + setupURL + "  (create your admin account)"
	default:
		return "sign in:    with the account you created"
	}
}

func waitDevReady(ctx context.Context, base string, exited <-chan struct{}) error {
	deadline := time.NewTimer(devReadyTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(devReadyPoll)
	defer tick.Stop()
	for {
		if devHealthy(ctx, base) {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("interrupted: %w", ctx.Err())
		case <-exited:
			return errors.New("the process exited during startup")
		case <-deadline.C:
			return fmt.Errorf("no response from %s after %s", base, devReadyTimeout)
		case <-tick.C:
		}
	}
}

func devHealthy(ctx context.Context, base string) bool {
	rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, base+"/api/v1/brand", nil)
	if err != nil {
		return false
	}
	resp, err := devHTTPClient.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func tailFile(path string, n int) string {
	raw, err := os.ReadFile(path) //nolint:gosec // path is under the operator's own data dir
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

type devStatusResult struct {
	Running   bool   `json:"running"`
	PID       int    `json:"pid,omitempty"`
	Dashboard string `json:"dashboard_url,omitempty"`
	AppsPort  int    `json:"apps_http_port,omitempty"`
	DataDir   string `json:"data_dir"`
	AdminFile string `json:"admin_file,omitempty"`
	SetupURL  string `json:"setup_url,omitempty"`
	Container string `json:"container,omitempty"`
}

func devStatus(prog string, o devOptions, stdout, stderr io.Writer) int {
	res := devStatusResult{DataDir: o.dataDir}
	st, ok, err := localmode.ReadState(o.dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s dev status: %v\n", prog, err)
		return exitNetwork
	}
	var admin localmode.Admin
	if ok && supervisorAlive(st) {
		res = devStatusResult{Running: true, PID: st.PID, Dashboard: st.Dashboard, AppsPort: st.HTTPPort, DataDir: st.DataDir}
		var has bool
		if admin, has, err = localmode.LoadAdmin(st.DataDir); err != nil {
			_, _ = fmt.Fprintf(stderr, "%s dev status: %v\n", prog, err)
			return exitNetwork
		}
		if has {
			res.AdminFile = localmode.AdminFilePath(st.DataDir)
		}
		res.SetupURL = devSetupLink(context.Background(), st)
		res.Container = st.Container
	}
	if o.jsonOut {
		if err := writeJSONValue(stdout, res); err != nil {
			_, _ = fmt.Fprintf(stderr, "%s dev status: %v\n", prog, err)
			return exitNetwork
		}
		return exitOK
	}
	if !res.Running {
		_, _ = fmt.Fprintf(stdout, "not running (data dir %s)\nstart it with: %s dev\n", res.DataDir, prog)
		return exitOK
	}
	_, _ = fmt.Fprintf(stdout, "running (pid %d)\n  dashboard: %s\n  apps:      %s\n  data dir:  %s\n  %s\n",
		res.PID, res.Dashboard, localmode.AppURL("<app>.localhost", res.AppsPort), res.DataDir, devSignInLine(res.DataDir, admin, res.SetupURL))
	if res.Container != "" {
		_, _ = fmt.Fprintf(stdout, "  container: %s\n", res.Container)
	}
	return exitOK
}

func devStop(prog string, o devOptions, stdout, stderr io.Writer) int {
	st, ok, err := localmode.ReadState(o.dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s dev stop: %v\n", prog, err)
		return exitNetwork
	}
	if !ok || !supervisorAlive(st) {
		localmode.ClearState(o.dataDir)
		_, _ = fmt.Fprintf(stdout, "not running (data dir %s)\nif it was started with a custom directory, pass the same --data-dir\n", o.dataDir)
		return exitOK
	}
	if err := terminateProcess(st.PID, o.dataDir); err != nil {
		_, _ = fmt.Fprintf(stderr, "%s dev stop: %v\n", prog, err)
		return exitNetwork
	}
	deadline := time.Now().Add(devStopTimeout)
	for time.Now().Before(deadline) {
		if !supervisorAlive(st) {
			_, _ = fmt.Fprintln(stdout, "stopped")
			return exitOK
		}
		time.Sleep(devReadyPoll)
	}
	_, _ = fmt.Fprintf(stderr, "%s dev stop: pid %d is still shutting down after %s\n", prog, st.PID, devStopTimeout)
	return exitNetwork
}

// takeStopRequest consumes the file "dev stop" leaves where it cannot signal.
func takeStopRequest(dataDir string) bool {
	return os.Remove(filepath.Join(dataDir, devStopFileName)) == nil
}

var devHTTPClient = &http.Client{Timeout: 2 * time.Second}

func openBrowser(ctx context.Context, url string) error {
	// Tests and locked-down hosts set this so no real browser tab ever opens.
	if v := os.Getenv(envNoBrowser); v != "" && v != "0" {
		return errBrowserDisabled
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.CommandContext(ctx, "open", url) //nolint:gosec // fixed binary, loopback url built by this package
	case "windows":
		cmd = exec.CommandContext(ctx, "rundll32", "url.dll,FileProtocolHandler", url) //nolint:gosec // fixed binary, loopback url built by this package
	default:
		cmd = exec.CommandContext(ctx, "xdg-open", url) //nolint:gosec // fixed binary, loopback url built by this package
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("launch browser: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// envNoBrowser turns every browser launch into a no-op; the URL is still printed.
const envNoBrowser = "LEVELRAIL_NO_BROWSER"

var errBrowserDisabled = errors.New("browser launch disabled by " + envNoBrowser)

const devLastDirFile = "last-custom-dir"

// recordCustomDevDir leaves a pointer in the default dir when an instance
// starts elsewhere, so stop and status without --data-dir can find it.
func recordCustomDevDir(defaultDir, dir string) error {
	ptr := filepath.Join(defaultDir, devLastDirFile)
	if filepath.Clean(dir) == filepath.Clean(defaultDir) {
		if err := os.Remove(ptr); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("clear data dir pointer: %w", err)
		}
		return nil
	}
	if err := os.MkdirAll(defaultDir, 0o750); err != nil {
		return fmt.Errorf("create default data dir: %w", err)
	}
	if err := os.WriteFile(ptr, []byte(dir), 0o600); err != nil {
		return fmt.Errorf("write data dir pointer: %w", err)
	}
	return nil
}

// followCustomDevDir returns the recorded custom dir only while an
// instance there is still alive, and only when the default has none.
func followCustomDevDir(defaultDir string) (string, bool) {
	if st, ok, _ := localmode.ReadState(defaultDir); ok && supervisorAlive(st) {
		return "", false
	}
	b, err := os.ReadFile(filepath.Join(defaultDir, devLastDirFile)) //nolint:gosec // fixed file name under the per-user default dir
	if err != nil {
		return "", false
	}
	dir := strings.TrimSpace(string(b))
	if dir == "" || !filepath.IsAbs(dir) {
		return "", false
	}
	if st, ok, _ := localmode.ReadState(dir); ok && supervisorAlive(st) {
		return dir, true
	}
	return "", false
}
