// id: 6eaaf58db664

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/guest"
	"github.com/glincker/levelrail/internal/vmruntime/lima"
)

const (
	vmInstance     = "levelrail"
	vmGuestBin     = "/usr/local/bin/levelrail"
	vmGuestUnit    = "levelrail-controlplane.service"
	vmGuestData    = "/var/lib/levelrail/data"
	vmGuestEnvFile = "/etc/levelrail/controlplane.env"
	vmGuestHTTPS   = 443
	vmGuestAgent   = 8081
	vmAdminFile    = "admin-credentials"
	vmAdminName    = "admin"
	vmAdminUserEnv = "APP_ADMIN_USERNAME"
	vmGuestToken   = vmGuestData + "/desktop-token" //nolint:gosec // a file path, not a credential
	vmPollInterval = 2 * time.Second
	vmIngressFrom  = 8880
	vmPortProbes   = 50

	vmStatusMaxBytes = 4 << 10
	vmExitFail       = 1
)

// setupTokenRe is the shape the control plane generates: one line of base64url.
var setupTokenRe = regexp.MustCompile(`^[A-Za-z0-9_-]{32,128}$`)

// errLimactlMissing carries the install hint so every vm subcommand fails the same clear way.
var errLimactlMissing = errors.New("limactl not found; install Lima with `brew install lima`, then retry")

var errVMUnsupported = errors.New("the managed VM is not supported on this platform yet (macOS only for now; use `levelrail dev` instead)")

// vmRunner is the only door to limactl, so tests never boot a VM.
type vmRunner interface {
	Run(ctx context.Context, args ...string) ([]byte, error)
	Interactive(ctx context.Context, args ...string) error
}

// vmEnv is everything a vm command reads from the host.
type vmEnv struct {
	runner       vmRunner
	settingsPath string
	dataDir      string
	homeDir      string
	hostMemMiB   int
	hostCPUs     int
	arch         string
	portFree     localmode.PortFree
	v6           func(ctx context.Context, port int) v6State
	probe        func(ctx context.Context, port int) error
	needsSetup   func(ctx context.Context, port int) (bool, error)
	sleep        func(time.Duration)
	startWatch   func() error // spawns `vm watch` detached
	docker       func(ctx context.Context, args ...string) ([]byte, error)
	limaHome     string // empty means dataDir/lima
	limaShort    bool
}

func (e *vmEnv) adminPath() string { return filepath.Join(e.dataDir, vmAdminFile) }
func (e *vmEnv) limaDir() string {
	if e.limaHome != "" {
		return e.limaHome
	}
	return filepath.Join(e.dataDir, "lima")
}
func (e *vmEnv) instanceDir() string { return filepath.Join(e.limaDir(), vmInstance) }

const vmUsage = `Usage:
  %[1]s vm init [--memory MiB] [--cpus N] [--disk GiB] [--dashboard-port P] [--ingress-port P] [--control-plane-bin PATH] [--no-start] [--print-password]
  %[1]s vm start [--control-plane-bin PATH]
  %[1]s vm stop
  %[1]s vm status [--json]
  %[1]s vm logs [--lines N]   (control plane log from the guest; env APP_VM_LOG_LINES, default 200)
  %[1]s vm shell   (a guest shell; the VM user has passwordless sudo, the VM is the boundary)
  %[1]s vm set <memory|cpus|disk|dashboard-port|ingress-port|shares-max|isolation-recheck> <value>
  %[1]s vm set docker-socket <on|off>   (off by default; ISOLATION IS REDUCED while on)
  %[1]s vm docker-context [--apply]
  %[1]s vm recheck   (run the isolation check now; a failure stops the VM)
  %[1]s vm watch     (recheck on the interval while host Docker access is on; vm start runs it)
  %[1]s vm share add <absolute folder> [--guest-path /mnt/shares/NAME]
  %[1]s vm share rm <host folder|guest path>
  %[1]s vm share list [--json]
  %[1]s vm export [--encrypt AGE_RECIPIENT] <file>
  %[1]s vm upgrade --control-plane-bin PATH
  %[1]s vm reset --yes [--keep-credentials]
  %[1]s vm uninstall --yes
  %[1]s vm destroy --yes   (same as uninstall: deletes the VM and all its data)
  %[1]s vm token (--check | --exchange --cookie-jar PATH) [--json]

A new VM has no account: open the printed registration link (shown on a terminal; run vm start
again to reprint it) and create the admin. Headless: set APP_ADMIN_PASSWORD (and optionally
APP_ADMIN_USERNAME, default admin) at vm init to create the admin without registering.

Runs Levelrail in a private Linux VM with no host folders mounted unless you share one (macOS, experimental).
Shared folders are opt in, always read-only and apply on the next start.
Enable with APP_VM_EXPERIMENTAL=on. Settings live in a host file; env only seeds it at init.

Host Docker access (docker-socket on) gives the docker command on this Mac the VM's engine through
a private unix socket. Isolation is reduced while it is on: containers started that way skip
Levelrail's deploy rules, and a privileged one can read VM data and remove the firewall that keeps
the VM off this Mac and your network. The host rechecks isolation every isolation-recheck seconds
(60 to 3600, default 300) and stops the VM on failure; a privileged container can still fake the
result. docker-context never changes your current docker context.

Flags:
  --memory MiB             VM memory (env APP_VM_MEMORY_MIB, default 3072)
  --cpus N                 VM CPUs (env APP_VM_CPUS, default 2)
  --disk GiB               VM disk (env APP_VM_DISK_GIB, default 30)
  --dashboard-port P       host loopback dashboard port (env APP_VM_DASHBOARD_PORT, default: first free)
  --ingress-port P         host loopback app ingress port (env APP_VM_INGRESS_PORT, default: first free)
  --control-plane-bin PATH linux control plane binary to copy into the guest
  --no-start               init: create the VM but do not boot it
  --print-password         init: deprecated, prints the registration link even when not on a terminal
  --json                   status: print JSON

  --apply                  docker-context: create the "levelrail" context with the docker on PATH
  --encrypt RECIPIENT      export: encrypt with an age X25519 public key (age1...)
  --yes                    reset, uninstall, destroy: confirm the deletion listed first
  --keep-credentials       reset: keep the first-admin credentials file
  --cookie-jar PATH        token --exchange: write the session cookie here (mode 0600)

An export archive holds the control plane database and its secrets. Keep it private; without
--encrypt it is clear text. The token is never printed: --check tests it, --exchange uses it.

Limits: APP_VM_SHARES_MAX (8, stored in the settings file, at most 32).
Seeds: APP_VM_DOCKER_SOCKET (off), APP_VM_ISOLATION_RECHECK_SEC (300), read at vm init only.
Limits: APP_VM_UPGRADE_HEALTH_TIMEOUT (5m, stored in the settings file), APP_VM_SOCKET_PATH_MAX (104).
Limits: APP_VM_MEMORY_MAX_PERCENT (50), APP_VM_MEMORY_MIN_MIB (2048), APP_VM_BOOT_TIMEOUT (180s).
`

func runVM(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprintf(stdout, vmUsage, prog)
		return exitOK
	}
	// Parse flags first so a bad flag reports itself even while the gate is closed.
	if _, _, err := parseVMFlags(prog, args[0], args[1:], stderr); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if !vmExperimental(lookupEnv) {
		_, _ = fmt.Fprintf(stderr, "%s vm: experimental. Enable it with APP_VM_EXPERIMENTAL=on (for example `APP_VM_EXPERIMENTAL=on %s vm init`).\n", prog, prog)
		return exitUsage
	}
	env, err := newVMEnv(lookupEnv)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s vm: %v\n", prog, err)
		return vmExitFail
	}
	return vmDispatch(context.Background(), env, prog, args, stdout, stderr, lookupEnv)
}

func vmExperimental(env vmruntime.Lookup) bool {
	v, _ := env(vmruntime.EnvExperimental)
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "on", "true", "yes":
		return true
	}
	return false
}

type vmFlags struct {
	memory, cpus, disk, dashPort, ingPort, lines int
	bin                                          string
	noStart, jsonOut, printPassword              bool
	yes, keepCreds, check, exchange, apply       bool
	encrypt, cookieJar                           string
}

func parseVMFlags(prog, sub string, args []string, stderr io.Writer) (vmFlags, []string, error) {
	var f vmFlags
	fs := flag.NewFlagSet(prog+" vm "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch sub {
	case "init":
		fs.IntVar(&f.memory, "memory", 0, "VM memory in MiB (env APP_VM_MEMORY_MIB, default 3072)")
		fs.IntVar(&f.cpus, "cpus", 0, "VM CPUs (env APP_VM_CPUS, default 2)")
		fs.IntVar(&f.disk, "disk", 0, "VM disk in GiB (env APP_VM_DISK_GIB, default 30)")
		fs.IntVar(&f.dashPort, "dashboard-port", 0, "host loopback dashboard port (env APP_VM_DASHBOARD_PORT)")
		fs.IntVar(&f.ingPort, "ingress-port", 0, "host loopback app ingress port (env APP_VM_INGRESS_PORT)")
		fs.BoolVar(&f.printPassword, "print-password", false, "deprecated: print the registration link even when not on a terminal")
		fs.BoolVar(&f.noStart, "no-start", false, "create the VM but do not boot it")
		fs.StringVar(&f.bin, "control-plane-bin", "", "linux control plane binary to copy into the guest")
	case "start":
		fs.StringVar(&f.bin, "control-plane-bin", "", "linux control plane binary to copy into the guest")
	case "docker-context":
		fs.BoolVar(&f.apply, "apply", false, "create the docker context (never switches to it)")
	case "status":
		fs.BoolVar(&f.jsonOut, "json", false, "print the result as JSON")
	case "logs":
		fs.IntVar(&f.lines, "lines", 0, "number of log lines (env APP_VM_LOG_LINES, default 200)")
	case "export":
		fs.StringVar(&f.encrypt, "encrypt", "", "encrypt the archive to this age X25519 public key")
	case "upgrade":
		fs.StringVar(&f.bin, "control-plane-bin", "", "linux control plane binary to install in the guest")
	case "reset":
		fs.BoolVar(&f.yes, "yes", false, "confirm the deletion")
		fs.BoolVar(&f.keepCreds, "keep-credentials", false, "keep the first-admin credentials file")
	case "uninstall", "destroy":
		fs.BoolVar(&f.yes, "yes", false, "confirm the deletion")
	case "token":
		fs.BoolVar(&f.check, "check", false, "exit 0 when the guest token file exists")
		fs.BoolVar(&f.exchange, "exchange", false, "exchange the token for a dashboard session")
		fs.StringVar(&f.cookieJar, "cookie-jar", "", "file that receives the session cookie (mode 0600)")
		fs.BoolVar(&f.jsonOut, "json", false, "print the result as JSON")
	}
	if err := fs.Parse(args); err != nil {
		return f, nil, err
	}
	return f, fs.Args(), nil
}

func vmDispatch(ctx context.Context, env *vmEnv, prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	sub := args[0]
	switch sub {
	case "init", "start", "stop", "status", "logs", "shell", "set", "share", "export", "upgrade", "reset", "uninstall", "destroy", "token", "docker-context", "recheck", "watch":
	default:
		_, _ = fmt.Fprintf(stderr, "%s vm: unknown command %q (init, start, stop, status, logs, shell, set, share, export, upgrade, reset, uninstall, destroy, token, docker-context, recheck, watch)\n", prog, sub)
		return exitUsage
	}
	if sub == "share" {
		return env.share(ctx, prog, args[1:], stdout, stderr, lookupEnv)
	}
	f, rest, err := parseVMFlags(prog, sub, args[1:], stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if sub != "set" && sub != "export" && len(rest) > 0 {
		_, _ = fmt.Fprintf(stderr, "%s vm %s: unexpected argument %q\n", prog, sub, rest[0])
		return exitUsage
	}
	var code int
	switch sub {
	case "init":
		err = env.init(ctx, f, stdout, lookupEnv)
	case "start":
		err = env.start(ctx, f.bin, false, stdout, lookupEnv)
	case "stop":
		err = env.stop(ctx, stdout)
	case "status":
		err = env.status(ctx, f.jsonOut, stdout, lookupEnv)
	case "logs":
		err = env.logs(ctx, f.lines, stdout, lookupEnv)
	case "shell":
		err = env.shell(ctx)
	case "set":
		if len(rest) != 2 {
			_, _ = fmt.Fprintf(stderr, "%s vm set: want <key> <value>\n", prog)
			return exitUsage
		}
		err = env.set(ctx, rest[0], rest[1], stdout, lookupEnv)
	case "export":
		if len(rest) != 1 {
			_, _ = fmt.Fprintf(stderr, "%s vm export: want <file>\n", prog)
			return exitUsage
		}
		err = env.export(ctx, rest[0], f.encrypt, stdout)
	case "upgrade":
		err = env.upgrade(ctx, f.bin, stdout, lookupEnv)
	case "reset", "uninstall", "destroy":
		uninstall := sub != "reset"
		if !f.yes {
			env.printDeletion(stdout, uninstall, f.keepCreds)
			_, _ = fmt.Fprintf(stderr, "%s vm %s: nothing deleted; add --yes to confirm\n", prog, sub)
			return exitUsage
		}
		err = env.reset(ctx, uninstall, f.keepCreds, stdout)
	case "token":
		err = env.token(ctx, f, stdout)
	case "docker-context":
		err = env.dockerContext(ctx, f.apply, stdout)
	case "recheck":
		err = env.recheck(ctx, stdout, lookupEnv)
	case "watch":
		err = env.watch(ctx, stdout, lookupEnv)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s vm %s: %v\n", prog, sub, err)
		code = vmExitFail
	}
	return code
}

// checkLimaHome refuses a private Lima home with default or override files: Lima merges
// them into every instance, which could undo the isolation. Its own generated ssh keys in _config are fine.
func (e *vmEnv) checkLimaHome() error {
	for _, n := range []string{"default.yaml", "override.yaml", "always.yaml"} {
		cfg := filepath.Join(e.limaDir(), "_config", n)
		if _, err := os.Stat(cfg); err == nil {
			return fmt.Errorf("%s exists; remove it, Lima merges its files into every instance", cfg)
		}
	}
	return nil
}

func warnImageOverride(w io.Writer) {
	if lima.ImageOverrideFromEnv() != "" {
		_, _ = fmt.Fprintln(w, "warning: image override active ("+lima.ImageSHAEnv+" is set); for testing only")
	}
}

func (e *vmEnv) limits(lookupEnv vmruntime.Lookup) (lima.Limits, error) {
	return vmruntime.Limits(lookupEnv, e.hostMemMiB, e.hostCPUs, e.homeDir, e.dataDir)
}

func (e *vmEnv) load() (vmruntime.Settings, error) {
	s, err := vmruntime.Load(e.settingsPath)
	if errors.Is(err, vmruntime.ErrNotFound) {
		return s, errors.New("not initialised; run `levelrail vm init` first")
	}
	return s, err
}

// updateSettings reloads before writing, so a slow command never undoes a
// `vm set` or `vm share` change made while it ran. Callers set only their own fields.
func (e *vmEnv) updateSettings(apply func(*vmruntime.Settings)) error {
	s, err := e.load()
	if err != nil {
		return err
	}
	apply(&s)
	return vmruntime.Save(e.settingsPath, s)
}

// vmInfo is the subset of `limactl list --json` we use.
type vmInfo struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

func (e *vmEnv) instance(ctx context.Context) (*vmInfo, error) {
	out, err := e.runner.Run(ctx, "list", "--json")
	if err != nil {
		return nil, err
	}
	// limactl prints one JSON object per line.
	for _, line := range bytes.Split(out, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var v vmInfo
		if err := json.Unmarshal(line, &v); err != nil {
			return nil, fmt.Errorf("limactl list: %w", err)
		}
		if v.Name == vmInstance {
			return &v, nil
		}
	}
	return nil, nil
}

func pickPort(free localmode.PortFree, from int, used map[int]bool) (int, error) {
	for p := from; p < from+vmPortProbes; p++ {
		if !used[p] && free(p) {
			return p, nil
		}
	}
	return 0, fmt.Errorf("no free loopback port near %d", from)
}

// sidecar describes the control plane unit; the binary is copied after first boot.
func vmSidecar(s vmruntime.Settings) guest.Sidecar {
	unit := fmt.Sprintf(`[Unit]
Description=Levelrail control plane
After=docker.service network-online.target
Wants=docker.service
ConditionPathExists=%[1]s

[Service]
ExecStartPre=/usr/bin/install -d -m 0700 %[2]s
ExecStart=%[1]s
Restart=on-failure
Environment=APP_LOCAL_MODE=1
Environment=APP_DESKTOP_MODE=1
Environment=APP_DESKTOP_ALLOWED_PORTS=%[5]d,%[6]d
Environment=APP_DATA_DIR=%[2]s
Environment=APP_HTTP_ADDR=127.0.0.1:%[3]d
Environment=APP_INGRESS_HTTP_ADDR=127.0.0.1:%[4]d
Environment=APP_INGRESS_HTTPS_ADDR=127.0.0.1:%[7]d
Environment=APP_AGENT_ADDR=127.0.0.1:%[8]d
Environment=APP_NETWORK_POOL=%[10]s
EnvironmentFile=-%[9]s
Environment=APP_INGRESS_HTTP_REDIRECT=false
Environment=APP_PUBLIC_HOST=localhost
Environment=APP_CONTAINER_RUNTIME_SOCKET=unix:///var/run/docker.sock

[Install]
WantedBy=multi-user.target
`, vmGuestBin, vmGuestData, lima.DefaultDashboardGuest, lima.DefaultIngressGuest, s.DashboardPort, s.IngressPort, vmGuestHTTPS, vmGuestAgent, vmGuestEnvFile, s.ToLima().Guest.AppNetworkPool)
	return guest.Sidecar{BinaryPath: vmGuestBin, UnitName: vmGuestUnit, UnitContent: unit}
}

func (e *vmEnv) render(s vmruntime.Settings, l lima.Limits) ([]byte, error) {
	pinned, err := s.PinShares()
	if err != nil {
		return nil, err
	}
	ls := pinned.ToLima()
	ls.Sidecar = vmSidecar(s)
	if s.DockerSocket {
		ls.DockerSocketHostPath = e.dockerSocketPath()
	}
	return lima.Render(ls, l, lima.RenderOptions{Arch: e.arch, ImageSHA256Override: lima.ImageOverrideFromEnv()})
}

// ensureAdmin writes the headless admin file (mode 0600) only when APP_ADMIN_PASSWORD
// is set; otherwise the first account is registered with the setup code.
func (e *vmEnv) ensureAdmin(stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	pw, _ := lookupEnv(envAdminPassword)
	if _, err := os.Stat(e.adminPath()); err == nil {
		_, _ = fmt.Fprintf(stdout, "Reusing the kept first-admin credentials in %s (mode 0600).\n", e.adminPath())
		return nil
	}
	if pw == "" {
		return nil
	}
	user, _ := lookupEnv(vmAdminUserEnv)
	if user == "" {
		user = vmAdminName
	}
	if strings.ContainsAny(user+pw, "\r\n\x00") {
		return fmt.Errorf("%s and %s must be single lines", vmAdminUserEnv, envAdminPassword)
	}
	// Quoted so systemd's EnvironmentFile parser keeps spaces, quotes and backslashes.
	q := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	body := fmt.Sprintf("%s=\"%s\"\n%s=\"%s\"\n", vmAdminUserEnv, q.Replace(user), envAdminPassword, q.Replace(pw))
	if err := os.MkdirAll(e.dataDir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(e.adminPath(), []byte(body), 0o600); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Headless install: the admin from %s will be created; credentials are in %s (mode 0600).\n", envAdminPassword, e.adminPath())
	return nil
}

// printRegistration tells how to claim a VM that has no user yet. The setup code is
// shown only on a terminal or on explicit request, so captured output never holds it.
func (e *vmEnv) printRegistration(ctx context.Context, port int, showLink bool, stdout io.Writer) {
	if _, err := os.Stat(e.adminPath()); err == nil {
		return
	}
	needs, err := e.needsSetup(ctx, port)
	if err == nil && !needs {
		return
	}
	if why := e.loopbackBlock(ctx, port, true); why != "" {
		_, _ = fmt.Fprintf(stdout, "Registration link withheld: %s.\n", why)
		return
	}
	login := vmruntime.DashboardURL(port) + "login"
	manual := fmt.Sprintf("get the setup code with `levelrail vm shell`, then `sudo env APP_DATA_DIR=%s %s setup-token --plain`", vmGuestData, vmGuestBin)
	if err != nil {
		_, _ = fmt.Fprintf(stdout, "Could not check for an account. If there is none, register at %s and %s.\n", login, manual)
		return
	}
	if showLink || (!ciMode && stdoutIsTerminal(stdout)) {
		if token, terr := e.setupToken(ctx); terr == nil {
			_, _ = fmt.Fprintf(stdout, "No account yet. Create the first admin with this one time link (keep it private):\n  %s#setup=%s\n", login, token)
			return
		}
		_, _ = fmt.Fprintf(stdout, "No account yet, and the setup code could not be read. Register at %s and %s.\n", login, manual)
		return
	}
	_, _ = fmt.Fprintf(stdout, "No account yet. Run `levelrail vm start` in a terminal to print the registration link, or register at %s and %s.\n", login, manual)
}

// setupToken reads the code over the VM shell. Errors never carry command output.
func (e *vmEnv) setupToken(ctx context.Context) (string, error) {
	// sudo drops the unit's environment, so the guest data folder is named again.
	out, err := e.runner.Run(ctx, "shell", vmInstance, "--", "sudo", "env", "APP_DATA_DIR="+vmGuestData, vmGuestBin, "setup-token", "--plain")
	if err != nil {
		return "", errors.New("the VM could not print the setup code")
	}
	token := strings.TrimSpace(string(out))
	if !setupTokenRe.MatchString(token) {
		return "", errors.New("the VM sent something unexpected instead of a setup code")
	}
	return token, nil
}

// installAdmin puts the admin env file in the guest once; the control plane reads it only
// while no user exists, so a stale copy is harmless.
func (e *vmEnv) installAdmin(ctx context.Context) error {
	if _, err := os.Stat(e.adminPath()); err != nil {
		return nil
	}
	if _, err := e.runner.Run(ctx, "shell", vmInstance, "--", "sudo", "test", "-f", vmGuestEnvFile); err == nil {
		return nil
	}
	steps := [][]string{
		{"copy", e.adminPath(), vmInstance + ":/tmp/lr-admin.env"},
		{"shell", vmInstance, "--", "sudo", "install", "-D", "-m", "0600", "/tmp/lr-admin.env", vmGuestEnvFile},
		{"shell", vmInstance, "--", "rm", "-f", "/tmp/lr-admin.env"},
		{"shell", vmInstance, "--", "sudo", "systemctl", "try-restart", vmGuestUnit},
	}
	for _, a := range steps {
		if _, err := e.runner.Run(ctx, a...); err != nil {
			return err
		}
	}
	return nil
}

func (e *vmEnv) init(ctx context.Context, f vmFlags, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	if err := e.checkLimaHome(); err != nil {
		return err
	}
	warnImageOverride(stdout)
	inst, err := e.instance(ctx)
	if err != nil {
		return err
	}
	if inst != nil {
		return errors.New("the VM already exists; use `vm set` to change settings")
	}
	s, err := vmruntime.Load(e.settingsPath)
	if errors.Is(err, vmruntime.ErrNotFound) {
		if s, err = vmruntime.SeedFromEnv(lookupEnv); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	for _, o := range []struct {
		v   int
		dst *int
	}{{f.memory, &s.MemoryMiB}, {f.cpus, &s.CPUs}, {f.disk, &s.DiskGiB}, {f.dashPort, &s.DashboardPort}, {f.ingPort, &s.IngressPort}} {
		if o.v > 0 {
			*o.dst = o.v
		}
	}
	s.Applied = nil
	if err := e.choosePorts(&s); err != nil {
		return err
	}
	l, err := e.limits(lookupEnv)
	if err != nil {
		return err
	}
	yaml, err := e.render(s, l)
	if err != nil {
		return err
	}
	// The data folder is separate when a short Lima home is in use.
	if err := errors.Join(os.MkdirAll(e.limaDir(), 0o700), os.MkdirAll(e.dataDir, 0o700)); err != nil {
		return err
	}
	if err := e.ensureAdmin(stdout, lookupEnv); err != nil {
		return err
	}
	tmpl := filepath.Join(e.dataDir, "levelrail.yaml")
	if err := os.WriteFile(tmpl, yaml, 0o600); err != nil {
		return err
	}
	if err := vmruntime.Save(e.settingsPath, s); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Creating the VM (%d MiB, %d CPUs, %d GiB disk)...\n", s.MemoryMiB, s.CPUs, s.DiskGiB)
	if _, err := e.runner.Run(ctx, "create", "--tty=false", "--name="+vmInstance, tmpl); err != nil {
		return err
	}
	if f.noStart {
		_, _ = fmt.Fprintln(stdout, "Created. Boot it with `levelrail vm start`.")
		return nil
	}
	return e.start(ctx, f.bin, f.printPassword, stdout, lookupEnv)
}

// choosePorts fills unset ports and replaces taken ones, telling the caller via the settings.
func (e *vmEnv) choosePorts(s *vmruntime.Settings) error {
	used := map[int]bool{}
	if s.DashboardPort == 0 || !e.portFree(s.DashboardPort) {
		p, err := localmode.ChoosePorts(0, e.portFree)
		if err != nil {
			return err
		}
		s.DashboardPort = p.Dashboard
	}
	used[s.DashboardPort] = true
	if s.IngressPort == 0 || used[s.IngressPort] || !e.portFree(s.IngressPort) {
		p, err := pickPort(e.portFree, vmIngressFrom, used)
		if err != nil {
			return err
		}
		s.IngressPort = p
	}
	return nil
}

func (e *vmEnv) guestRead(ctx context.Context, path string) ([]byte, error) {
	return e.runner.Run(ctx, "shell", vmInstance, "--", "sudo", "cat", path)
}

// bootID is read over limactl so a status file left by an earlier boot never counts.
func (e *vmEnv) bootID(ctx context.Context) (string, error) {
	out, err := e.runner.Run(ctx, "shell", vmInstance, "--", "cat", "/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// waitIsolation polls the guest self-check; a fail result returns at once.
func (e *vmEnv) waitIsolation(ctx context.Context, deadline time.Time) error {
	for {
		raw, err := e.guestRead(ctx, guest.StatusPath)
		if err == nil {
			boot, berr := e.bootID(ctx)
			if berr == nil {
				if st, perr := guest.ParseStatus(raw, boot); perr == nil {
					if !st.Passed() {
						return errors.New("guest isolation check failed")
					}
					return nil
				}
			}
		}
		if time.Now().After(deadline) {
			return errors.New("guest isolation status did not appear in time")
		}
		e.sleep(vmPollInterval)
	}
}

func (e *vmEnv) start(ctx context.Context, bin string, showLink bool, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	if err := e.checkLimaHome(); err != nil {
		return err
	}
	warnImageOverride(stdout)
	s, err := e.load()
	if err != nil {
		return err
	}
	inst, err := e.instance(ctx)
	if err != nil {
		return err
	}
	if inst == nil {
		return errors.New("no VM found; run `levelrail vm init`")
	}
	timeout, err := vmruntime.BootTimeout(lookupEnv)
	if err != nil {
		return err
	}
	l, err := e.limits(lookupEnv)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(timeout)
	bctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	if inst.Status != "Running" {
		if err := e.prepareStart(bctx, &s, l, stdout); err != nil {
			return err
		}
		if err := e.markStarting(deadline); err != nil {
			return err
		}
		defer e.clearStarting()
		_, _ = fmt.Fprintln(stdout, "Starting the VM...")
		if _, err := e.runner.Run(bctx, "start", "--tty=false", vmInstance); err != nil {
			e.failClosed(ctx)
			return fmt.Errorf("start failed, VM stopped: %w", err)
		}
		// Checked again after the mount, so a folder swapped while booting does not stay shared.
		if _, err := s.PinShares(); err != nil {
			e.failClosed(ctx)
			return fmt.Errorf("%w; the VM was stopped", err)
		}
	}
	if err := e.waitIsolation(bctx, deadline); err != nil {
		e.failClosed(ctx)
		return fmt.Errorf("%w; the VM was stopped (limit %s)", err, timeout)
	}
	before := s
	// Recorded once the guest is up, so mounted shares are known even if a later step fails.
	s.Applied = &vmruntime.Applied{MemoryMiB: s.MemoryMiB, CPUs: s.CPUs, DiskGiB: s.DiskGiB, DashboardPort: s.DashboardPort, IngressPort: s.IngressPort, Shares: s.Shares, DockerSocket: s.DockerSocket}
	if s.DockerSocket {
		s.Applied.RecheckSec = s.RecheckInterval()
	}
	if inst.Status != "Running" {
		// Applied is what this boot mounted, even if the stored settings changed meanwhile.
		if err := e.updateSettings(func(cur *vmruntime.Settings) { cur.Applied, cur.LastRecheck = s.Applied, nil }); err != nil {
			e.failClosed(ctx)
			return fmt.Errorf("%w; the VM was stopped", err)
		}
	}
	if err := e.installAdmin(bctx); err != nil {
		e.failClosed(ctx)
		return fmt.Errorf("%w; the VM was stopped", err)
	}
	if err := e.installBinary(bctx, bin); err != nil {
		e.failClosed(ctx)
		return fmt.Errorf("%w; the VM was stopped", err)
	}
	live := before
	if inst.Status != "Running" {
		live = s
	}
	// Before the dashboard wait, which can fail and leave the VM up: an open socket must not run unwatched.
	if e.socketActive(live, true) {
		if err := e.guardSocket(stdout); err != nil {
			e.failClosed(ctx)
			return fmt.Errorf("%w; the VM was stopped", err)
		}
	}
	url := vmruntime.DashboardURL(s.DashboardPort)
	if err := e.waitDashboard(bctx, s.DashboardPort, deadline); err != nil {
		return fmt.Errorf("%w (the VM is running; check `levelrail vm status`)", err)
	}
	if why := e.loopbackBlock(bctx, s.DashboardPort, true); why != "" {
		return fmt.Errorf("the VM is running, but the dashboard link is withheld: %s", why)
	}
	if why := e.loopbackBlock(bctx, s.IngressPort, true); why != "" {
		_, _ = fmt.Fprintf(stdout, "warning: do not open apps yet: %s.\n", why)
	}
	if e.v6(bctx, s.DashboardPort) == v6Unheld {
		_, _ = fmt.Fprintln(stdout, "warning: the VM does not hold [::1] on the dashboard port; restart it before relying on the link.")
	}
	_, _ = fmt.Fprintf(stdout, "Dashboard: %s\nDesktop token: %s (inside the VM, root only)\n", url, vmGuestToken)
	e.printRegistration(bctx, s.DashboardPort, showLink, stdout)
	return nil
}

// prepareStart re-renders the instance config so stored settings take effect.
func (e *vmEnv) prepareStart(ctx context.Context, s *vmruntime.Settings, l lima.Limits, stdout io.Writer) error {
	oldD, oldI := s.DashboardPort, s.IngressPort
	if err := e.choosePorts(s); err != nil {
		return err
	}
	if s.DashboardPort != oldD || s.IngressPort != oldI {
		_, _ = fmt.Fprintf(stdout, "A configured port was taken; using dashboard %d and ingress %d instead.\n", s.DashboardPort, s.IngressPort)
		if err := e.updateSettings(func(cur *vmruntime.Settings) {
			cur.DashboardPort, cur.IngressPort = s.DashboardPort, s.IngressPort
		}); err != nil {
			return err
		}
	}
	yaml, err := e.render(*s, l)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(e.instanceDir(), 0o700); err != nil {
		return err
	}
	if err := e.prepareSocketDir(s.DockerSocket); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(e.instanceDir(), "lima.yaml"), yaml, 0o600); err != nil {
		return err
	}
	if s.Applied != nil && s.DiskGiB > s.Applied.DiskGiB {
		_, err = e.runner.Run(ctx, "edit", "--tty=false", "--disk="+strconv.Itoa(s.DiskGiB), vmInstance)
	}
	return err
}

// failClosed stops the VM on its own context, since the boot one may be expired.
func (e *vmEnv) failClosed(ctx context.Context) {
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	_, _ = e.runner.Run(sctx, "stop", "--force", vmInstance)
}

func (e *vmEnv) installBinary(ctx context.Context, bin string) error {
	if bin == "" {
		if _, err := e.runner.Run(ctx, "shell", vmInstance, "--", "test", "-x", vmGuestBin); err == nil {
			return nil
		}
		return errors.New("no control plane in the guest; pass --control-plane-bin PATH (a linux build)")
	}
	steps := [][]string{
		{"copy", bin, vmInstance + ":/tmp/levelrail-cp"},
		{"shell", vmInstance, "--", "sudo", "install", "-m", "0755", "/tmp/levelrail-cp", vmGuestBin},
		// enable, not only restart: the provision step skipped enabling it while the binary was missing.
		{"shell", vmInstance, "--", "sudo", "systemctl", "enable", vmGuestUnit},
		{"shell", vmInstance, "--", "sudo", "systemctl", "restart", vmGuestUnit},
	}
	for _, a := range steps {
		if _, err := e.runner.Run(ctx, a...); err != nil {
			return err
		}
	}
	return nil
}

func (e *vmEnv) waitDashboard(ctx context.Context, port int, deadline time.Time) error {
	for {
		if err := e.probe(ctx, port); err == nil {
			return nil
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return fmt.Errorf("dashboard did not answer on port %d in time", port)
		}
		e.sleep(vmPollInterval)
	}
}

// vmGet dials loopback but sends the desktop Host name, which is all the
// control plane accepts.
func vmGet(ctx context.Context, port int, path string) (*http.Response, error) {
	p := strconv.Itoa(port)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+p+path, nil)
	if err != nil {
		return nil, err
	}
	req.Host = vmruntime.DashboardHost + ":" + p
	c := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return c.Do(req)
}

// httpNeedsSetup asks the public setup status whether the VM still has no user.
func httpNeedsSetup(ctx context.Context, port int) (bool, error) {
	resp, err := vmGet(ctx, port, "/api/v1/auth/setup-status")
	if err != nil {
		return false, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("setup status returned %d", resp.StatusCode)
	}
	var body struct {
		NeedsSetup *bool `json:"needs_setup"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, vmStatusMaxBytes)).Decode(&body); err != nil || body.NeedsSetup == nil {
		return false, errors.New("setup status was not understood")
	}
	return *body.NeedsSetup, nil
}

func httpProbe(ctx context.Context, port int) error {
	resp, err := vmGet(ctx, port, "/healthz")
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	// The safe-mode recovery page also answers, so only a healthy control plane counts.
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz returned %d", resp.StatusCode)
	}
	return nil
}

func (e *vmEnv) stop(ctx context.Context, stdout io.Writer) error {
	inst, err := e.instance(ctx)
	if err != nil {
		return err
	}
	if inst == nil {
		return errors.New("no VM found; run `levelrail vm init`")
	}
	if inst.Status != "Running" {
		_, _ = fmt.Fprintln(stdout, "The VM is not running.")
		return nil
	}
	if _, err := e.runner.Run(ctx, "stop", vmInstance); err != nil {
		return err
	}
	e.endWatch()
	_, _ = fmt.Fprintln(stdout, "Stopped.")
	return nil
}

const defaultVMLogLines = 200

func (e *vmEnv) logs(ctx context.Context, lines int, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	if lines <= 0 {
		n, err := vmruntime.IntEnv(lookupEnv, "APP_VM_LOG_LINES", defaultVMLogLines)
		if err != nil || n == 0 {
			n = defaultVMLogLines
		}
		lines = n
	}
	inst, err := e.instance(ctx)
	if err != nil {
		return err
	}
	if inst == nil || inst.Status != "Running" {
		return errors.New("the VM is not running; run `levelrail vm start`")
	}
	out, err := e.runner.Run(ctx, "shell", vmInstance, "--", "sudo", "journalctl", "-u", vmGuestUnit, "-n", strconv.Itoa(lines), "--no-pager")
	if err != nil {
		return err
	}
	_, _ = stdout.Write(out)
	return nil
}

func (e *vmEnv) shell(ctx context.Context) error {
	inst, err := e.instance(ctx)
	if err != nil {
		return err
	}
	if inst == nil || inst.Status != "Running" {
		return errors.New("the VM is not running; run `levelrail vm start`")
	}
	return e.runner.Interactive(ctx, "shell", vmInstance)
}

var vmNotes = []string{
	"containers with network_mode host are denied in the VM (firewall output chain; deployer rejection is a follow-up)",
	"the VM user has passwordless sudo inside the guest; the VM is the boundary",
}

type vmStatusReport struct {
	State        string `json:"state"`
	MemoryMiB    int    `json:"memory_mib"`
	CPUs         int    `json:"cpus"`
	DiskGiB      int    `json:"disk_gib"`
	DashboardURL string `json:"dashboard_url"`
	// DashboardBlocked says why the address is withheld.
	DashboardBlocked string                   `json:"dashboard_blocked,omitempty"`
	IngressPort      int                      `json:"ingress_port"`
	Forwards         []string                 `json:"forwards"`
	Shares           []string                 `json:"shares"`
	Pending          []string                 `json:"pending_restart"`
	EnvDiffers       []string                 `json:"env_differs,omitempty"`
	DockerSocket     vmDockerStatus           `json:"docker_socket"`
	Isolation        string                   `json:"isolation"`
	IsolationInfo    []guest.Check            `json:"isolation_checks,omitempty"`
	DiskUsage        string                   `json:"disk_usage,omitempty"`
	ImageOverride    bool                     `json:"image_override"`
	LimaHomeShort    bool                     `json:"lima_home_short"`
	UpgradeBackup    *vmruntime.UpgradeBackup `json:"upgrade_backup,omitempty"`
	Notes            []string                 `json:"notes"`
}

func (e *vmEnv) status(ctx context.Context, jsonOut bool, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	s, err := e.load()
	if err != nil {
		return err
	}
	inst, err := e.instance(ctx)
	if err != nil {
		return err
	}
	r := vmStatusReport{
		State: "not created", MemoryMiB: s.MemoryMiB, CPUs: s.CPUs, DiskGiB: s.DiskGiB,
		DashboardURL: vmruntime.DashboardURL(s.DashboardPort), IngressPort: s.IngressPort,
		Forwards: []string{fmt.Sprintf("127.0.0.1:%d -> dashboard (%s)", s.DashboardPort, vmruntime.DashboardHost), fmt.Sprintf("127.0.0.1:%d -> app ingress", s.IngressPort)},
		Shares:   shareLines(s, inst != nil && inst.Status == "Running"), Pending: s.Pending(), Isolation: "unknown (VM not running)",
		ImageOverride: lima.ImageOverrideFromEnv() != "", Notes: vmNotes,
		LimaHomeShort: e.limaShort, UpgradeBackup: s.UpgradeBackup,
	}
	if r.Pending == nil {
		r.Pending = []string{}
	}
	seed, serr := vmruntime.SeedFromEnv(lookupEnv)
	if serr == nil {
		for _, d := range []struct {
			name, envName string
			env, stored   int
		}{
			{"memory", vmruntime.EnvMemoryMiB, seed.MemoryMiB, s.MemoryMiB},
			{"cpus", vmruntime.EnvCPUs, seed.CPUs, s.CPUs},
			{"disk", vmruntime.EnvDiskGiB, seed.DiskGiB, s.DiskGiB},
		} {
			if v, ok := lookupEnv(d.envName); ok && strings.TrimSpace(v) != "" && d.env != d.stored {
				r.EnvDiffers = append(r.EnvDiffers, d.name)
			}
		}
	}
	if inst != nil {
		r.State = strings.ToLower(inst.Status)
	}
	if inst != nil && inst.Status == "Running" {
		r.Isolation = "no result"
		if raw, rerr := e.guestRead(ctx, guest.StatusPath); rerr == nil {
			boot, _ := e.bootID(ctx)
			if st, perr := guest.ParseStatus(raw, boot); perr == nil {
				r.Isolation = st.Result
				r.IsolationInfo = st.Checks
				if !st.Passed() {
					r.Isolation = "fail"
				}
			} else {
				r.Isolation = "unreadable"
			}
		}
		if out, derr := e.runner.Run(ctx, "shell", vmInstance, "--", "df", "-h", "--output=used,size,pcent", "/"); derr == nil {
			r.DiskUsage = strings.Join(strings.Fields(strings.ReplaceAll(string(out), "\n", " ")), " ")
		}
	}
	if err := e.dockerStatus(ctx, &r, s, inst != nil && inst.Status == "Running"); err != nil {
		return err
	}
	e.guardStatus(ctx, &r, s, r.State == "running")
	if jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(r)
	}
	_, _ = fmt.Fprintf(stdout, "State:      %s\nMemory:     %d MiB\nCPUs:       %d\nDisk:       %d GiB\nDashboard:  %s\nIsolation:  %s\n", r.State, r.MemoryMiB, r.CPUs, r.DiskGiB, r.dashboardLine(), r.Isolation)
	for _, c := range r.IsolationInfo {
		_, _ = fmt.Fprintf(stdout, "  check %-24s %s\n", c.Name, c.Result)
	}
	for _, f := range r.Forwards {
		_, _ = fmt.Fprintf(stdout, "Forward:    %s\n", f)
	}
	if len(r.Shares) == 0 {
		_, _ = fmt.Fprintln(stdout, "Shares:     none")
	}
	for _, sh := range r.Shares {
		_, _ = fmt.Fprintf(stdout, "Share:      %s\n", sh)
	}
	if r.DiskUsage != "" {
		_, _ = fmt.Fprintf(stdout, "Disk use:   %s\n", r.DiskUsage)
	}
	if b := r.UpgradeBackup; b != nil {
		_, _ = fmt.Fprintf(stdout, "Upgrade:    %s at %s, backup %s\n", b.Result, b.At, b.Path)
	}
	if r.ImageOverride {
		_, _ = fmt.Fprintln(stdout, "Warning:    image override active (testing only)")
	}
	for _, line := range r.DockerSocket.lines() {
		_, _ = fmt.Fprintln(stdout, line)
	}
	for _, n := range r.Notes {
		_, _ = fmt.Fprintf(stdout, "Note:       %s\n", n)
	}
	if len(r.Pending) > 0 {
		_, _ = fmt.Fprintf(stdout, "Pending:    %s (applies on next start)\n", strings.Join(r.Pending, ", "))
	}
	for _, d := range r.EnvDiffers {
		_, _ = fmt.Fprintf(stdout, "Note:       env differs from the stored %s value; env only seeds, use `vm set`\n", d)
	}
	return nil
}

func (e *vmEnv) set(ctx context.Context, key, value string, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	s, err := e.load()
	if err != nil {
		return err
	}
	if key == "docker-socket" {
		return e.setDockerSocket(ctx, s, value, stdout, lookupEnv)
	}
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return fmt.Errorf("%s: %q is not a whole number", key, value)
	}
	next := s
	switch key {
	case "memory":
		next.MemoryMiB = n
	case "cpus":
		next.CPUs = n
	case "disk":
		if n < s.DiskGiB {
			return fmt.Errorf("disk can only grow (currently %d GiB)", s.DiskGiB)
		}
		next.DiskGiB = n
	case "dashboard-port":
		next.DashboardPort = n
	case "ingress-port":
		next.IngressPort = n
	case "shares-max":
		if n < 1 || n > lima.SharesCeiling {
			return fmt.Errorf("shares-max must be 1 to %d", lima.SharesCeiling)
		}
		next.SharesMax = n
	case "isolation-recheck":
		if n < guest.MinRecheckSec || n > guest.MaxRecheckSec {
			return fmt.Errorf("isolation-recheck must be %d to %d seconds", guest.MinRecheckSec, guest.MaxRecheckSec)
		}
		next.RecheckSec = n
	default:
		return fmt.Errorf("unknown key %q (memory, cpus, disk, dashboard-port, ingress-port, shares-max, docker-socket, isolation-recheck)", key)
	}
	l, err := e.limits(lookupEnv)
	if err != nil {
		return err
	}
	if err := next.Validate(l); err != nil {
		return err
	}
	if err := vmruntime.Save(e.settingsPath, next); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "%s set to %d.\n", key, n)
	e.printRestartHint(ctx, stdout)
	return nil
}

func vmHostArch() string {
	if runtime.GOARCH == "amd64" {
		return "x86_64"
	}
	return "aarch64"
}
