// id: 6eaaf58db664

package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/macosrt"
	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/guest"
	"github.com/glincker/levelrail/internal/vmruntime/leftovers"
	"github.com/glincker/levelrail/internal/vmruntime/lima"
	"github.com/glincker/levelrail/internal/vmruntime/logargs"
	"github.com/glincker/levelrail/internal/vmruntime/setupprogress"
	"github.com/glincker/levelrail/internal/vmruntime/timemachine"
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
var errLimactlMissing error = limaMissingError{}

// limaMissingError words itself late, so it uses the command name the person typed.
type limaMissingError struct{}

func (limaMissingError) Error() string {
	return "limactl not found; run `" + vmProg() + " vm init` (it offers to download Lima), `" + vmProg() + " vm lima install` or `brew install lima`"
}

// errCodeNotInstalled tells a script that the VM tooling is not set up yet.
const errCodeNotInstalled = "not_installed"

// vmProg is the command name the person typed.
func vmProg() string { return cmp.Or(cliProg, brand.DefaultClientCommand()) }

var errVMUnsupported = errors.New("the managed VM is not supported on this platform yet (macOS only for now; use `" + vmProg() + " dev` instead)")

// vmRunner is the only door to limactl, so tests never boot a VM.
type vmRunner interface {
	Run(ctx context.Context, args ...string) ([]byte, error)
	Interactive(ctx context.Context, args ...string) error
}

// vmEnv is everything a vm command reads from the host.
type vmEnv struct {
	awake     func() func()       // keeps the Mac awake; nil skips
	pressure  func() (int, error) // macOS memory pressure level; nil skips
	announce  vmAnnounce          // says a long job ended; nil skips
	runner    vmRunner
	preflight func() error // refuses a Mac that cannot run the VM; nil skips
	// processes lists pid and command line, for recovery after a crash; nil skips it.
	processes func(ctx context.Context) (map[int]string, error)
	routes    func(ctx context.Context) (string, error) // the Mac routing table; nil skips the clash check
	tmutil    timemachine.Runner
	// dataBackup is set when an export also copies app volumes and databases.
	dataBackup   *dataBackup
	settingsPath string
	dataDir      string
	homeDir      string
	hostMemMiB   int
	hostCPUs     int
	arch         string
	portFree     localmode.PortFree
	holder       func(ctx context.Context, port int) string
	input        func(stdout io.Writer) io.Reader // nil answers mean nobody to ask
	freeDisk     func(string) (int64, error)
	strictPorts  bool // a start must use the stored ports or fail
	v6           func(ctx context.Context, port int) v6State
	probe        func(ctx context.Context, port int) error
	needsSetup   func(ctx context.Context, port int) (bool, error)
	sleep        func(time.Duration)
	startWatch   func() error // spawns `vm watch` detached
	docker       func(ctx context.Context, args ...string) ([]byte, error)
	limaHome     string // empty means dataDir/lima
	limaShort    bool
	hostLabel    string           // model family of this Mac, empty when unknown
	now          func() time.Time // nil means time.Now
	resolve      vmruntime.Resolver
	ownAddrs     func() ([]netip.Addr, error)           // addresses the VM must never be given
	secretInput  func(stdout io.Writer) (string, error) // reads a proxy URL without echo
	// verifyRelease checks a downloaded release's signature; nil requires a real one.
	verifyRelease  func(ctx context.Context, checksumsPath, bundlePath string) (string, error)
	stepTimeout    time.Duration          // limit for one guest step in upgrade and recover; 0 is none
	logOpts        logargs.Options        // unit, age, errors and follow of `vm logs`
	exportPath     string                 // the archive being written
	progress       *setupprogress.Emitter // script output for init, start and recreate; nil prints none
	allowDowngrade bool
}

func (e *vmEnv) adminPath() string { return filepath.Join(e.dataDir, vmAdminFile) }
func (e *vmEnv) limaDir() string {
	if e.limaHome != "" {
		return e.limaHome
	}
	return filepath.Join(e.dataDir, "lima")
}
func (e *vmEnv) instanceDir() string { return filepath.Join(e.limaDir(), vmInstance) }

func worksWithoutLima(args []string) bool {
	switch args[0] {
	case "uninstall", "destroy":
		return true
	case "autostart":
		return len(args) > 1 && (args[1] == "off" || args[1] == "status")
	}
	return false
}

func runVM(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if printVMHelp(prog, args, stdout) {
		return exitOK
	}
	if settings, err := vmruntime.DefaultPath(); err == nil && rootGuard(stderr, prog, "vm", args, filepath.Dir(settings)) {
		return exitUsage
	}
	// Before newVMEnv, which needs the limactl this command installs.
	if args[0] == "lima" {
		return runVMLima(prog, args[1:], stdout, stderr, lookupEnv)
	}
	// Parse flags first so a bad flag reports itself even while the gate is closed.
	var f vmFlags
	var err error
	// import reads its own flags, which parseVMFlags does not know.
	if args[0] != "import" {
		f, _, err = parseVMFlags(prog, args[0], args[1:], stderr)
	}
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if !vmEnabled(lookupEnv) {
		return vmGateError(stdout, stderr, f.jsonOut, vmOffMessage(prog+" vm"))
	}
	env, err := newVMEnv(lookupEnv)
	// Removing the VM and its login item must not first ask for the Lima that is already gone.
	if errors.Is(err, errLimactlMissing) && worksWithoutLima(args) {
		env, err = newVMEnvWithoutLima(lookupEnv)
	}
	if args[0] == "init" && errors.Is(err, errLimactlMissing) {
		installed, oerr := offerLima(f, stdout, stderr, lookupEnv)
		switch {
		case oerr != nil:
			err = oerr
		case installed:
			env, err = newVMEnv(lookupEnv)
		}
	}
	if err == nil && args[0] == "init" {
		var reload bool
		if reload, err = refreshOldLima(prog, f, stdout, stderr, lookupEnv); err == nil && reload {
			env, err = newVMEnv(lookupEnv)
		}
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s vm: %v\n", prog, err)
		if errors.Is(err, errLimactlMissing) && (f.jsonOut || errorsAsJSON) {
			out := jsonError{Error: err.Error(), Code: errCodeNotInstalled, ExitCode: vmExitFail, Hint: "run " + prog + " vm init"}
			if werr := writeJSONValue(stdout, out); werr != nil {
				_, _ = fmt.Fprintln(stderr, werr)
			}
		}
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

// vmEnabled is true unless APP_VM_ENABLED turns the vm commands off.
func vmEnabled(env vmruntime.Lookup) bool {
	v, _ := env(vmruntime.EnvEnabled)
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "0", "off", "false", "no":
		return false
	}
	return true
}

func vmOffMessage(what string) string {
	return what + ": the managed VM is turned off by " + vmruntime.EnvEnabled + ". Unset it or set it to on."
}

// vmCommand is a vm command that runs as written, even when this shell turns the VM off.
func vmCommand(prog, sub string, env vmruntime.Lookup) string {
	cmd := prog + " vm " + sub
	if !vmEnabled(env) {
		cmd = vmruntime.EnvEnabled + "=on " + cmd
	}
	return cmd
}

// vmGateError refuses a gated command, with the usual error object on stdout in JSON mode.
func vmGateError(stdout, stderr io.Writer, jsonOut bool, msg string) int {
	_, _ = fmt.Fprintln(stderr, msg)
	if jsonOut || errorsAsJSON {
		gate := vmruntime.EnvEnabled
		if strings.Contains(msg, vmruntime.EnvExperimental) {
			gate = vmruntime.EnvExperimental
		}
		out := jsonError{Error: msg, Code: errCodeValidation, ExitCode: exitUsage,
			Hint: "set " + gate + "=on and run the same command again"}
		if err := writeJSONValue(stdout, out); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
		}
	}
	return exitUsage
}

type vmFlags struct {
	memory, cpus, disk, dashPort, ingPort, lines int
	bin                                          string
	noStart, jsonOut, printPassword, force       bool
	yes, keepCreds, check, exchange, apply       bool
	restore, keep                                bool
	encrypt, cookieJar, user                     string
	verbose                                      bool
	allowDowngrade, withData, allowLowDisk       bool
	version                                      string
	logOpts                                      logargs.Options
}

const vmVersionUsage = "release tag of the server to download, verify and install, such as v1.2.3"

const allowDowngradeUsage = "install even if the guest runs a newer or unreadable version"

func parseVMFlags(prog, sub string, args []string, stderr io.Writer) (vmFlags, []string, error) {
	var f vmFlags
	fs := flag.NewFlagSet(prog+" vm "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)
	// The subcommand word comes before the flags, and flag parsing stops at it.
	var words []string
	if sub == "os-updates" && len(args) > 0 && args[0] == "status" {
		words, args = args[:1], args[1:]
	}
	switch sub {
	case "init":
		fs.BoolVar(&f.jsonOut, "json", false, "print progress and the result as JSON lines")
		fs.IntVar(&f.memory, "memory", 0, "VM memory in MiB (env APP_VM_MEMORY_MIB, default 3072)")
		fs.IntVar(&f.cpus, "cpus", 0, "VM CPUs (env APP_VM_CPUS, default 2)")
		fs.IntVar(&f.disk, "disk", 0, "VM disk in GiB (env APP_VM_DISK_GIB, default 30)")
		fs.IntVar(&f.dashPort, "dashboard-port", 0, "host loopback dashboard port (env APP_VM_DASHBOARD_PORT)")
		fs.IntVar(&f.ingPort, "ingress-port", 0, "host loopback app ingress port (env APP_VM_INGRESS_PORT)")
		fs.BoolVar(&f.printPassword, "print-password", false, "deprecated: print the registration link even when not on a terminal")
		fs.BoolVar(&f.noStart, "no-start", false, "create the VM but do not boot it")
		fs.BoolVar(&f.yes, "yes", false, "do not ask before installing Lima or rebuilding lost settings")
		fs.StringVar(&f.bin, "control-plane-bin", "", "linux control plane binary to copy into the guest")
	case "start":
		fs.BoolVar(&f.jsonOut, "json", false, "print progress and the result as JSON lines")
		fs.BoolVar(&f.allowLowDisk, "allow-low-disk", false, "start even when this Mac is nearly out of disk")
		fs.StringVar(&f.bin, "control-plane-bin", "", "linux control plane binary to copy into the guest")
		fs.BoolVar(&f.allowDowngrade, "allow-downgrade", false, allowDowngradeUsage)
	case "recreate":
		fs.BoolVar(&f.jsonOut, "json", false, "print progress and the result as JSON lines")
		fs.StringVar(&f.bin, "control-plane-bin", "", "linux control plane binary (default: the one saved at init)")
		fs.BoolVar(&f.yes, "yes", false, "confirm deleting the half set up VM")
	case "recover":
		fs.BoolVar(&f.restore, "restore", false, "put the upgrade backup back (needs --yes)")
		fs.BoolVar(&f.keep, "keep", false, "keep what runs now if the dashboard and isolation check pass")
		fs.BoolVar(&f.yes, "yes", false, "confirm the restore")
		fs.BoolVar(&f.jsonOut, "json", false, "print the result as JSON")
	case "stop":
		fs.BoolVar(&f.force, "force", false, "stop even while another operation is in progress, which will then fail")
	case "restart":
		fs.BoolVar(&f.force, "force", false, "stop even while another operation is in progress, which will then fail")
		fs.BoolVar(&f.allowLowDisk, "allow-low-disk", false, "start even when this Mac is nearly out of disk")
		fs.StringVar(&f.bin, "control-plane-bin", "", "linux control plane binary to copy into the guest")
		fs.BoolVar(&f.allowDowngrade, "allow-downgrade", false, allowDowngradeUsage)
	case "docker-context":
		fs.BoolVar(&f.apply, "apply", false, "create the docker context (never switches to it)")
	case "status", "top", "speed", "os-updates":
		fs.BoolVar(&f.jsonOut, "json", false, "print the result as JSON")
	case "clean":
		fs.BoolVar(&f.yes, "yes", false, "remove what is listed")
		fs.BoolVar(&f.jsonOut, "json", false, "print the result as JSON")
	case "logs":
		fs.IntVar(&f.lines, "lines", 0, "number of log lines (env APP_VM_LOG_LINES, default 200)")
		fs.BoolVar(&f.logOpts.Follow, "follow", false, "keep printing new lines until Control C")
		fs.StringVar(&f.logOpts.Since, "since", "", "only lines newer than this, such as 10m")
		fs.BoolVar(&f.logOpts.Errors, "errors", false, "only errors")
		fs.StringVar(&f.logOpts.Unit, "unit", "server", "server or engine")
	case "export":
		fs.StringVar(&f.encrypt, "encrypt", "", "encrypt the archive to this age X25519 public key")
		fs.BoolVar(&f.withData, "with-data", false, "also copy app volumes and databases; stops apps briefly")
		fs.BoolVar(&f.yes, "yes", false, "with --with-data: do not ask before stopping apps")
	case "upgrade":
		fs.StringVar(&f.bin, "control-plane-bin", "", "linux control plane binary to install in the guest")
		fs.StringVar(&f.version, "version", "", vmVersionUsage)
		fs.BoolVar(&f.allowDowngrade, "allow-downgrade", false, allowDowngradeUsage)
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
	case "reset-password":
		fs.StringVar(&f.user, "user", "", "account to reset (default: env APP_ADMIN_USERNAME, else admin)")
		fs.BoolVar(&f.yes, "yes", false, "do not ask before resetting")
	case "reclaim":
		fs.BoolVar(&f.jsonOut, "json", false, "print the result as JSON")
		fs.BoolVar(&f.verbose, "verbose", false, "also print the trim and usage output of the VM")
	case "login", "open":
		fs.BoolVar(&f.jsonOut, "json", false, "print the result as JSON")
	}
	if err := fs.Parse(args); err != nil {
		return f, nil, err
	}
	return f, append(words, fs.Args()...), nil
}

func vmDispatch(ctx context.Context, env *vmEnv, prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	sub := args[0]
	switch sub {
	case "init", "start", "recreate", "stop", "restart", "autostart", "status", "logs", "shell", "set", "share", "egress", "export", "upgrade", "recover", "reset", "uninstall", "destroy", "token", "login", "docker-context", "recheck", "watch", "reclaim", "top", "speed", "os-updates", "clean", "open", "config", "import", "reset-password":
	default:
		_, _ = fmt.Fprintf(stderr, "%s vm: unknown command %q (init, start, recreate, stop, restart, autostart, status, logs, shell, set, share, egress, export, upgrade, recover, reset, uninstall, destroy, token, login, docker-context, recheck, watch, reclaim, top, speed, os-updates, clean, open, config, import, reset-password)\n", prog, sub)
		return exitUsage
	}
	if env.awake != nil {
		switch sub {
		case "init", "recreate", "upgrade", "export", "import":
			defer env.awake()()
		}
	}
	if sub == "share" {
		return env.share(ctx, prog, args[1:], stdout, stderr, lookupEnv)
	}
	if sub == "egress" {
		return env.egress(ctx, prog, args[1:], stdout, stderr, lookupEnv)
	}
	if sub == "import" {
		return env.importCommand(ctx, prog, args[1:], os.Stdin, stdout, stderr, lookupEnv)
	}
	if sub == "config" {
		return env.config(ctx, prog, args[1:], os.Stdin, stdout, stderr, lookupEnv)
	}
	if sub == "shell" && len(args) > 1 && args[1] == "--" {
		return env.shellExit(ctx, prog, args[2:], stderr)
	}
	f, rest, err := parseVMFlags(prog, sub, args[1:], stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if sub != "set" && sub != "export" && sub != "autostart" && sub != "os-updates" && len(rest) > 0 {
		_, _ = fmt.Fprintf(stderr, "%s vm %s: unexpected argument %q\n", prog, sub, rest[0])
		return exitUsage
	}
	env.allowDowngrade = f.allowDowngrade
	// Before restart stops the VM, so a refusal leaves it as it was.
	if sub == "start" || sub == "restart" {
		env.warnMemoryPressure(stderr)
		if err := env.checkStartDisk(f.allowLowDisk, stderr, lookupEnv); err != nil {
			_, _ = fmt.Fprintf(stderr, "%s vm %s: %v\n", prog, sub, err)
			return vmExitFail
		}
	}
	var code int
	human := stdout
	if f.jsonOut && (sub == "init" || sub == "start" || sub == "recreate") {
		// Scripts read only JSON lines from stdout.
		env.progress = &setupprogress.Emitter{W: stdout}
		env.progress.Step(setupprogress.StepCheck)
		human, stdout = stdout, stderr
	}
	started := time.Now()
	defer func() { env.announceDone(sub, f.jsonOut, err, time.Since(started), stderr, lookupEnv) }()
	switch sub {
	case "open":
		err = env.open(ctx, f.jsonOut, human)
	case "init":
		err = env.exclusive(sub, func() error { return env.init(ctx, f, stdout, lookupEnv) })
		if err == nil && !f.noStart && !f.jsonOut && !ciMode && stdoutIsTerminal(stdout) {
			printVMNextSteps(stdout)
		}
	case "start":
		err = env.exclusive(sub, func() error { return env.start(ctx, f.bin, false, stdout, lookupEnv) })
		if gone := loginItemBroken(); err == nil && gone != "" {
			_, _ = fmt.Fprintf(stdout, "warning: %s.\n", autostartBrokenLine(gone))
		}
	case "recreate":
		err = env.exclusive(sub, func() error { return env.recreate(ctx, f, stdout, lookupEnv) })
		if errors.Is(err, errNotConfirmed) {
			_, _ = fmt.Fprintf(stderr, "%s vm recreate: %v\n", prog, err)
			return exitUsage
		}
	case "stop":
		err = env.stopCommand(ctx, f.force, stdout)
	case "restart":
		err = env.restartVM(ctx, f, stdout, lookupEnv)
	case "status":
		err = env.status(ctx, f.jsonOut, stdout, lookupEnv)
	case "logs":
		env.logOpts = f.logOpts
		err = env.logs(ctx, f.lines, stdout, lookupEnv)
	case "reset-password":
		err = env.exclusive(sub, func() error { return env.resetPassword(ctx, f.user, f.yes, stdout, lookupEnv) })
	case "shell":
		return env.shellExit(ctx, prog, nil, stderr)
	case "autostart":
		if len(rest) != 1 || (rest[0] != "on" && rest[0] != "off" && rest[0] != "status") {
			_, _ = fmt.Fprintf(stderr, "%s vm autostart: want on, off or status\n", prog)
			return exitUsage
		}
		err = env.autostart(rest[0], systemAutostartHost(), stdout)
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
		if f.withData {
			env.dataBackup = &dataBackup{yes: f.yes, lookup: lookupEnv}
		}
		err = env.exclusive(sub, func() error { return env.export(ctx, rest[0], f.encrypt, stdout) })
	case "upgrade":
		err = env.exclusive(sub, func() error { return env.upgrade(ctx, f.bin, f.version, stdout, lookupEnv) })
	case "recover":
		err = env.exclusive(sub, func() error { return env.recover(ctx, f, stdout, lookupEnv) })
		if errors.Is(err, errRestoreNotConfirmed) {
			_, _ = fmt.Fprintf(stderr, "%s vm recover: %v\n", prog, err)
			return exitUsage
		}
	case "reset", "uninstall", "destroy":
		uninstall := sub != "reset"
		if !f.yes {
			env.printDeletion(stdout, uninstall, f.keepCreds)
			_, _ = fmt.Fprintf(stderr, "%s vm %s: nothing deleted; add --yes to confirm\n", prog, sub)
			return exitUsage
		}
		err = env.exclusive(sub, func() error { return env.reset(ctx, uninstall, f.keepCreds, stdout) })
	case "reclaim":
		err = env.exclusive(sub, func() error { return env.reclaim(ctx, f.jsonOut, f.verbose, stdout) })
	case "token":
		err = env.token(ctx, f, stdout)
	case "login":
		err = env.login(ctx, prog, f.jsonOut, stdout, stderr, lookupEnv)
	case "docker-context":
		err = env.dockerContext(ctx, f.apply, stdout)
	case "recheck":
		if err = env.guardOwn(ctx, stdout); err == nil {
			err = env.recheck(ctx, stdout, lookupEnv)
		}
	case "watch":
		err = env.watch(ctx, stdout, lookupEnv)
	case "top":
		err = env.top(ctx, f.jsonOut, stdout, lookupEnv)
	case "speed":
		err = env.speed(ctx, f.jsonOut, stdout, lookupEnv)
	case "os-updates":
		if len(rest) != 1 || rest[0] != "status" {
			_, _ = fmt.Fprintf(stderr, "%s vm os-updates: want status\n", prog)
			return exitUsage
		}
		err = env.osUpdates(ctx, f.jsonOut, stdout, lookupEnv)
	case "clean":
		err = env.exclusive(sub, func() error { return env.clean(ctx, f.yes, f.jsonOut, stdout) })
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s vm %s: %v\n", prog, sub, err)
		code = vmExitFail
	}
	if env.progress != nil {
		if err == nil {
			env.progress.Step(setupprogress.StepReady)
		}
		env.progress.W = human
		code = env.progress.Done(err)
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
		if _, serr := os.Stat(filepath.Join(e.instanceDir(), "lima.yaml")); serr == nil {
			return s, errors.New("the VM exists but its settings file is missing; run `" + vmProg() + " vm init --yes` to rebuild it")
		}
		return s, errors.New("not initialised; run `" + vmProg() + " vm init` first")
	}
	if settingsDamaged(err) {
		return s, fmt.Errorf("%w; run `%s vm init` to rebuild it from the VM's own config", err, vmProg())
	}
	return s, err
}

// updateSettings reloads before writing, so a slow command never undoes a
// `vm set` or `vm share` change made while it ran. Callers set only their own fields.
func (e *vmEnv) updateSettings(apply func(*vmruntime.Settings)) error {
	return e.mutate(func(s *vmruntime.Settings) error { apply(s); return nil })
}

// mutate is updateSettings for changes that can be refused against the freshly loaded file.
func (e *vmEnv) mutate(apply func(*vmruntime.Settings) error) error {
	err := vmruntime.Update(e.settingsPath, apply)
	if errors.Is(err, vmruntime.ErrNotFound) {
		return errors.New("not initialised; run `" + cliProg + " vm init` first")
	}
	return err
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

// sidecar describes the control plane unit; the binary is copied after first boot.
func vmSidecar(s vmruntime.Settings) guest.Sidecar {
	buildCA := ""
	if s.CompanyCA != nil {
		buildCA = "Environment=APP_BUILD_CA_FILE=" + guest.SystemCABundle + "\n"
	}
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
Environment=APP_LOCAL_PUBLIC_HTTP_PORT=%[6]d
Environment=APP_DESKTOP_MODE=1
Environment=APP_DESKTOP_ALLOWED_PORTS=%[5]d,%[6]d
Environment=APP_DATA_DIR=%[2]s
Environment=APP_HTTP_ADDR=127.0.0.1:%[3]d
Environment=APP_INGRESS_HTTP_ADDR=127.0.0.1:%[4]d
Environment=APP_INGRESS_HTTPS_ADDR=127.0.0.1:%[7]d
Environment=APP_AGENT_ADDR=127.0.0.1:%[8]d
Environment=APP_NETWORK_POOL=%[10]s
EnvironmentFile=-%[9]s
EnvironmentFile=-%[11]s
Environment=APP_BUILD_PROXY_FILE=%[11]s
%[12]sEnvironment=APP_INGRESS_HTTP_REDIRECT=false
Environment=APP_PUBLIC_HOST=localhost
Environment=APP_CONTAINER_RUNTIME_SOCKET=unix:///var/run/docker.sock

[Install]
WantedBy=multi-user.target
`, vmGuestBin, vmGuestData, lima.DefaultDashboardGuest, lima.DefaultIngressGuest, s.DashboardPort, s.IngressPort, vmGuestHTTPS, vmGuestAgent, vmGuestEnvFile, s.ToLima().Guest.AppNetworkPool, guest.ProxyEnvPath, buildCA)
	return guest.Sidecar{BinaryPath: vmGuestBin, UnitName: vmGuestUnit, UnitContent: unit}
}

func (e *vmEnv) render(s vmruntime.Settings, l lima.Limits) ([]byte, error) {
	pinned, err := s.PinShares()
	if err != nil {
		return nil, err
	}
	ls := pinned.ToLima()
	ls.Sidecar = vmSidecar(s)
	ls.Guest.HostLabel = e.hostLabel
	if s.DockerSocket {
		ls.DockerSocketHostPath = e.dockerSocketPath()
	}
	if err := s.LoadNetworkSecrets(e.dataDir, &ls.Guest.Network); err != nil {
		return nil, err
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
	manual := fmt.Sprintf("get the setup code with `"+cliProg+" vm shell`, then `sudo env APP_DATA_DIR=%s %s setup-token --plain`", vmGuestData, vmGuestBin)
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
	_, _ = fmt.Fprintf(stdout, "No account yet. Register at %s (the one time link is left out of captured output). If asked for a setup code, %s.\n", login, manual)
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

// resumeInit starts a VM that is already there. It never deletes or recreates it or its data.
func (e *vmEnv) resumeInit(ctx context.Context, f vmFlags, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	s, err := vmruntime.Load(e.settingsPath)
	if err != nil {
		if s, err = e.rebuildSettings(ctx, f, err, stdout, lookupEnv); err != nil {
			return err
		}
	}
	_, _ = fmt.Fprintln(stdout, "The VM already exists, so it is kept.")
	if f.memory > 0 || f.cpus > 0 || f.disk > 0 || f.dashPort > 0 || f.ingPort > 0 {
		_, _ = fmt.Fprintln(stdout, "Size and port flags are ignored for an existing VM; change them with `"+vmProg()+" vm set`.")
	}
	bin := f.bin
	// On a finished VM a new binary is an upgrade, which needs its backup step.
	if !s.SetupIncomplete() && bin != "" {
		bin = ""
		_, _ = fmt.Fprintln(stdout, "--control-plane-bin is ignored for a finished VM; use `"+vmProg()+" vm upgrade`.")
	}
	if f.noStart {
		_, _ = fmt.Fprintln(stdout, "Not started. Boot it with `"+vmProg()+" vm start`.")
		return nil
	}
	return e.start(ctx, bin, f.printPassword, stdout, lookupEnv)
}

func (e *vmEnv) init(ctx context.Context, f vmFlags, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	if err := e.checkLimaHome(); err != nil {
		return err
	}
	inst, err := e.instance(ctx)
	if err != nil {
		return err
	}
	if inst != nil {
		return e.resumeInit(ctx, f, stdout, lookupEnv)
	}
	if err := e.checkPreflight(); err != nil {
		return err
	}
	warnImageOverride(stdout)
	s, err := vmruntime.Load(e.settingsPath)
	if errors.Is(err, vmruntime.ErrNotFound) {
		if s, err = vmruntime.SeedFromEnv(lookupEnv); err != nil {
			return err
		}
		if err := e.seedNetwork(ctx, &s, lookupEnv); err != nil {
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
	next := vmProg() + " vm init"
	if f.bin != "" {
		next += " --control-plane-bin " + f.bin
	}
	// Fetched before anything is created, so a failed download leaves no half set up VM.
	fetchedTag := ""
	if tag, released := releaseTag(); f.bin == "" && released {
		fetchedTag = tag
		if err := interruptible(ctx, next, func(ctx context.Context) (err error) {
			f.bin, err = e.keepControlPlane(ctx, lookupEnv, stdout)
			return err
		}); err != nil {
			return err
		}
	}
	if s.Setup, err = newSetup(f.bin, s.Setup, fetchedTag); err != nil {
		return err
	}
	if err := e.firstPorts(ctx, &s, f, stdout, lookupEnv); err != nil {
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
	// Only what init decides is written over a file that exists, so a `vm set` made meanwhile stays.
	if err := vmruntime.Upsert(e.settingsPath, s, func(cur *vmruntime.Settings) {
		cur.DashboardPort, cur.IngressPort, cur.Applied, cur.Setup = s.DashboardPort, s.IngressPort, nil, s.Setup
		// A VM created now holds nothing, so nothing is unknown about it.
		cur.Rebuilt = false
		if f.memory > 0 {
			cur.MemoryMiB = s.MemoryMiB
		}
		if f.cpus > 0 {
			cur.CPUs = s.CPUs
		}
		if f.disk > 0 {
			cur.DiskGiB = s.DiskGiB
		}
	}); err != nil {
		return err
	}
	e.progress.Step(setupprogress.StepCreate)
	return interruptible(ctx, next, func(ctx context.Context) error {
		_, _ = fmt.Fprintf(stdout, "Creating the VM (%d MiB, %d CPUs, %d GiB disk)...\n", s.MemoryMiB, s.CPUs, s.DiskGiB)
		e.printSetupNeeds(stdout)
		// Before the download, or the cache entry would not count as ours.
		e.claimImages(tmpl)
		if _, err := e.runner.Run(ctx, "create", "--tty=false", "--name="+vmInstance, tmpl); err != nil {
			if ctx.Err() != nil {
				e.dropHalfCreated(ctx)
			}
			e.releaseImages()
			return macosrt.ExplainLima(err)
		}
		if f.noStart {
			_, _ = fmt.Fprintln(stdout, "Created. Boot it with `"+vmProg()+" vm start`.")
			return nil
		}
		if err := e.start(ctx, f.bin, f.printPassword, stdout, lookupEnv); err != nil {
			return err
		}
		e.printImageCache(stdout)
		return nil
	})
}

// interruptible lets Ctrl-C cancel fn's work, and says which command carries on from there.
func interruptible(ctx context.Context, next string, fn func(context.Context) error) error {
	ictx, release := bootSignals(ctx)
	defer release()
	err := fn(ictx)
	if err != nil && errors.Is(ictx.Err(), context.Canceled) {
		return fmt.Errorf("interrupted, nothing is left running; to continue run `%s`", next)
	}
	return err
}

// dropHalfCreated removes what a cut off create left, so the next run does not take it for a VM.
func (e *vmEnv) dropHalfCreated(ctx context.Context) {
	dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), vmCleanupTimeout)
	defer cancel()
	_, _ = e.runner.Run(dctx, "delete", "--force", vmInstance)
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
	return e.waitCheck(ctx, e.fixedClock(deadline))
}

func (e *vmEnv) waitCheck(ctx context.Context, clock *bootClock) error {
	for {
		if errors.Is(ctx.Err(), context.Canceled) {
			return fmt.Errorf("interrupted: %w", ctx.Err())
		}
		rctx, cancel := context.WithDeadline(ctx, clock.readBy(e.clockNow()))
		passed, err := e.isolationPassed(rctx)
		if err == nil && !passed {
			err = clock.follow(rctx, e)
		}
		cancel()
		if err != nil || passed {
			return err
		}
		if clock.expired() {
			return errors.New("guest isolation status did not appear in time")
		}
		e.sleep(vmPollInterval)
	}
}

// isolationPassed is true on a pass from this boot, an error on a fail, and neither while there is no result.
func (e *vmEnv) isolationPassed(ctx context.Context) (bool, error) {
	p, err := e.probeGuest(ctx, vmIsolationScript)
	if err != nil || !p.hasStatus {
		return false, nil //nolint:nilerr // no result yet, the caller keeps waiting
	}
	st, err := guest.ParseStatus(p.status, p.boot)
	if err != nil {
		return false, nil //nolint:nilerr // a stale or half written file
	}
	if !st.Passed() {
		return false, errors.New("guest isolation check failed")
	}
	return true, nil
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
		return errors.New("no VM found; run `" + vmProg() + " vm init`")
	}
	// The server is held until recovery, so a start would time out and stop the VM.
	if err := e.refuseUnfinishedImport(); err != nil {
		return err
	}
	if inst.Status == vmStatusBroken {
		if inst, err = e.recoverUnclean(ctx, inst, stdout); err != nil {
			return err
		}
	}
	window, err := s.Window(lookupEnv)
	if err != nil {
		return err
	}
	normal, err := vmruntime.BootTimeout(lookupEnv)
	if err != nil {
		return err
	}
	l, err := e.limits(lookupEnv)
	if err != nil {
		return err
	}
	booting := inst.Status != "Running"
	setup := s.SetupIncomplete()
	if booting || setup {
		var release func()
		ctx, release = bootSignals(ctx)
		defer release()
	}
	// Only a binary named on the command line can downgrade; the saved one finishes its own setup.
	given := bin
	if setup {
		bin = setupBinary(s, bin, stdout)
	}
	clock := e.newClock(window)
	// fail stops the VM, first noting how far an unfinished setup got.
	fail := func(cause, msg error) error {
		e.saveServerLog(ctx, lookupEnv)
		if !setup {
			e.failClosed(ctx)
			return msg
		}
		stage := e.lastStage(ctx, clock)
		e.failClosed(ctx)
		if errors.Is(ctx.Err(), context.Canceled) {
			return msg
		}
		return e.noteSetupFailure(msg, cause, stage, lookupEnv)
	}
	// Trimmed here because launchd holds the autostart log open in append mode.
	_ = leftovers.TrimLog(filepath.Join(e.dataDir, vmAutostartLogName), vmLogMaxBytes(lookupEnv))
	if booting {
		e.progress.Step(setupprogress.StepBoot)
	}
	switch {
	case booting:
		if err := e.adoptShares(&s, l); err != nil {
			return err
		}
		if err := e.prepareWithin(ctx, clock, &s, l, stdout, lookupEnv); err != nil {
			return err
		}
		if err := e.markStarting(clock.current()); err != nil {
			return err
		}
		defer e.clearStarting()
		// A longer window moves the recheck pause with it, so a killed start still ends it.
		clock.extended = func(until time.Time) { _ = e.markStarting(until) }
		// The record of an earlier boot would hide what this one opens if it is cut off half way.
		if len(s.AllowedPairs()) > 0 {
			if err := e.updateSettings(func(cur *vmruntime.Settings) {
				if cur.Applied != nil {
					cur.Applied.Network = s.AppliedNow()
					cur.Applied.Network.Unconfirmed = true
				}
			}); err != nil {
				return err
			}
		}
		// Before the boot, so a start that is killed cannot leave the socket or a private host unwatched.
		if s.DockerSocket || len(s.AllowedPairs()) > 0 {
			if err := e.ensureWatch(); err != nil {
				return fmt.Errorf("could not start the isolation watcher, VM not started: %w", err)
			}
		}
		if setup {
			_, _ = fmt.Fprintf(stdout, "Starting the VM. First setup installs packages: up to %s, longer while it makes progress (at most %s).\n", window.Base, window.Max)
		} else {
			_, _ = fmt.Fprintln(stdout, "Starting the VM...")
		}
		for _, w := range e.rangeWarnings(ctx, s) {
			_, _ = fmt.Fprintf(stdout, "warning: %s\n", w)
		}
		if setup {
			_, _ = fmt.Fprintln(stdout, "The first boot installs packages.")
		}
		beat := startHeartbeat(stdout, durationEnv(lookupEnv, envVMProgressEvery, defVMProgressEvery), clock.stage)
		err := e.bootInstance(ctx, clock)
		beat()
		if err != nil {
			return fail(err, fmt.Errorf("start failed, VM stopped: %w", macosrt.ExplainLima(err)))
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			e.failClosed(ctx)
			return errors.New("start interrupted; the VM was stopped")
		}
		// Checked again after the mount, so a folder swapped while booting does not stay shared.
		if _, err := s.PinShares(); err != nil {
			e.failClosed(ctx)
			return fmt.Errorf("%w; the VM was stopped", err)
		}
	case e.socketActive(s, true):
		// The guest's own file never earns a pass for a VM that has been up: check from the host.
		if err := e.ensureWatch(); err != nil {
			e.failClosed(ctx)
			return fmt.Errorf("could not start the isolation watcher: %w; the VM was stopped", err)
		}
		if err := e.recheck(ctx, stdout, lookupEnv); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(stdout, "Warning: %s.\n", dockerReducedNote)
	}
	if !booting && len(openPairs(s)) > 0 {
		own, err := e.ownAddrs()
		if err := errors.Join(err, e.ensureWatch()); err != nil {
			return fmt.Errorf("the private hosts of the running VM cannot be guarded: %w", err)
		}
		if err := e.closeOwn(ctx, own, stdout); err != nil {
			return err
		}
	}
	e.progress.Step(setupprogress.StepIsolate)
	beat := startHeartbeat(stdout, durationEnv(lookupEnv, envVMProgressEvery, defVMProgressEvery), clock.stage)
	err = e.waitCheck(ctx, clock)
	beat()
	if err != nil {
		return fail(err, fmt.Errorf("%w; the VM was stopped (limit %s)", err, clock.limit()))
	}
	// A refused binary is not installed, but the VM still comes up on what it has.
	var refused error
	if given != "" {
		if refused = e.checkDowngrade(ctx, given, ""); refused != nil {
			bin = ""
		}
	}
	// With rebuilt settings a server in the guest is never swapped without a backup; only a missing one is filled in.
	if s.Rebuilt && bin != "" {
		have, err := e.guestTest(ctx, "-x", vmGuestBin)
		if err != nil {
			return fail(err, fmt.Errorf("%w; the VM was stopped", err))
		}
		if have {
			bin = ""
			_, _ = fmt.Fprintf(stdout, "--control-plane-bin is ignored until one start has completed with the rebuilt settings; then use `%s vm upgrade`.\n", cliProg)
		}
	}
	fetchedNow := false
	if bin == "" && refused == nil {
		// Before the deadline below, so the download does not eat into the boot limit.
		e.progress.Step(setupprogress.StepDownload)
		fetched, cleanup, err := e.fetchForFreshGuest(ctx, setup, lookupEnv, stdout)
		if err != nil {
			return fail(err, fmt.Errorf("%w; the VM was stopped", err))
		}
		defer cleanup()
		bin, fetchedNow = fetched, fetched != ""
	}
	// The check passed, so the remaining steps of a setup get a normal boot limit of their own,
	// not whatever is left of (or far beyond) the long first boot window.
	deadline := clock.current()
	if setup {
		deadline = time.Now().Add(normal)
	}
	bctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	if booting && deadline.After(clock.current()) {
		if err := e.markStarting(deadline); err != nil {
			return fail(err, fmt.Errorf("%w; the VM was stopped", err))
		}
	}
	// Recorded once the guest is up, so mounted shares are known even if a later step fails.
	s.Applied = &vmruntime.Applied{MemoryMiB: s.MemoryMiB, CPUs: s.CPUs, DiskGiB: s.DiskGiB, DashboardPort: s.DashboardPort, IngressPort: s.IngressPort, Shares: s.Shares, DockerSocket: s.DockerSocket, Network: s.AppliedNow()}
	if s.DockerSocket {
		s.Applied.RecheckSec = s.RecheckInterval()
	}
	if booting {
		// Applied is what this boot mounted, even if the stored settings changed meanwhile.
		if err := e.updateSettings(func(cur *vmruntime.Settings) {
			// Setup stays marked until the control plane is in, so a cut off start is still resumed.
			if setup && cur.Setup == nil {
				cur.Setup = &vmruntime.Setup{}
			}
			cur.Applied, cur.LastRecheck = s.Applied, nil
		}); err != nil {
			e.failClosed(ctx)
			return fmt.Errorf("%w; the VM was stopped", err)
		}
	}
	e.progress.Step(setupprogress.StepInstall)
	if err := e.installAdmin(bctx); err != nil {
		return fail(err, fmt.Errorf("%w; the VM was stopped", err))
	}
	if err := e.installBinary(bctx, bin); err != nil {
		return fail(err, fmt.Errorf("%w; the VM was stopped", err))
	}
	// Advice only, so a failed write never fails a start.
	_ = e.noteServerVersion(bin, fetchedNow)
	if setup {
		if err := e.updateSettings(func(cur *vmruntime.Settings) { cur.Setup = nil }); err != nil {
			e.failClosed(ctx)
			return fmt.Errorf("%w; the VM was stopped", err)
		}
		e.dropKept(bin)
		e.startFirstUpgrade(bctx)
	}
	// Before the dashboard wait, which can fail and leave the VM up: an open socket must not run unwatched.
	if booting && e.socketActive(s, true) {
		if err := e.guardSocket(stdout); err != nil {
			e.failClosed(ctx)
			return fmt.Errorf("%w; the VM was stopped", err)
		}
	}
	url := vmruntime.DashboardURL(s.DashboardPort)
	if err := e.waitDashboard(bctx, s.DashboardPort, deadline); err != nil {
		if booting && errors.Is(ctx.Err(), context.Canceled) {
			e.failClosed(ctx)
			return errors.New("start interrupted; the VM was stopped")
		}
		return fmt.Errorf("%w (the VM is running; check `"+vmProg()+" vm status`)", err)
	}
	e.waitForward(bctx, s.DashboardPort)
	if why := e.loopbackBlock(bctx, s.DashboardPort, true); why != "" {
		return fmt.Errorf("the VM is running, but the dashboard link is withheld: %s", why)
	}
	if why := e.loopbackBlock(bctx, s.IngressPort, true); why != "" {
		_, _ = fmt.Fprintf(stdout, "warning: do not open apps yet: %s.\n", why)
	}
	if booting {
		e.checkShares(bctx, s.Shares, stdout, lookupEnv)
	}
	if s.Rebuilt {
		e.settleRebuilt(bctx, stdout)
	}
	_, _ = fmt.Fprintf(stdout, "Dashboard: %s\n", url)
	e.printRegistration(bctx, s.DashboardPort, showLink, stdout)
	if refused != nil {
		return fmt.Errorf("the VM is running, but the control plane was not replaced: %w", refused)
	}
	return nil
}

// bootSignals turns an interrupt into a cancelled context, so a half finished boot is stopped. A
// second signal kills the process as usual; the watcher started before the boot covers that.
func bootSignals(ctx context.Context) (context.Context, func()) {
	sctx, stop := signal.NotifyContext(ctx, interruptSignals()...)
	context.AfterFunc(sctx, stop)
	return sctx, stop
}

func interruptSignals() []os.Signal {
	sigs := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) {
		sigs = append(sigs, syscall.SIGHUP)
	}
	return sigs
}

// holdSignals keeps repeated interrupts from killing the process until the returned func runs.
func holdSignals() func() {
	held := make(chan os.Signal, 1)
	signal.Notify(held, interruptSignals()...)
	return func() { signal.Stop(held) }
}

// adoptShares records identities for shares added before they were stored, and reloads s.
func (e *vmEnv) adoptShares(s *vmruntime.Settings, l lima.Limits) error {
	if !s.NeedsShareIdentity() {
		return nil
	}
	return e.mutate(func(cur *vmruntime.Settings) error {
		if err := cur.AdoptShareIdentities(l); err != nil {
			return err
		}
		*s = *cur
		return nil
	})
}

// prepareStart re-renders the instance config so stored settings take effect.
func (e *vmEnv) prepareStart(ctx context.Context, s *vmruntime.Settings, l lima.Limits, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	if err := e.restartPorts(ctx, s, stdout, lookupEnv); err != nil {
		return err
	}
	if err := e.checkPrivateHosts(ctx, *s, stdout); err != nil {
		return err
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
// refuseUnfinishedImport stops work that would run over a half swapped data folder.
func (e *vmEnv) refuseUnfinishedImport() error {
	pending, err := e.importPending()
	if err != nil {
		return err
	}
	if pending {
		return errors.New(unfinishedImportLine())
	}
	return nil
}

func unfinishedImportLine() string {
	return "an import did not finish; run `" + vmProg() + " vm recover` first"
}

const vmCleanupTimeout = 2 * time.Minute

func (e *vmEnv) failClosed(ctx context.Context) {
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), vmCleanupTimeout)
	defer cancel()
	_, _ = e.runner.Run(sctx, "stop", "--force", vmInstance)
}

func (e *vmEnv) installBinary(ctx context.Context, bin string) error {
	if bin == "" {
		have, err := e.guestTest(ctx, "-x", vmGuestBin)
		if err != nil || have {
			return err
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
		return errors.New("no VM found; run `" + vmProg() + " vm init`")
	}
	if inst.Status != "Running" {
		_, _ = fmt.Fprintln(stdout, "The VM is not running.")
		return nil
	}
	e.saveServerLog(ctx, os.LookupEnv)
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
	o := e.logOpts
	o.ServerUnit, o.Lines = vmGuestUnit, lines
	argv, err := logargs.Command(o, time.Now())
	if err != nil {
		return err
	}
	if inst == nil || inst.Status != "Running" {
		return e.lastLogs(stdout)
	}
	if o.Follow {
		return e.followLog(ctx, argv)
	}
	out, err := e.guestPlain(ctx, argv...)
	if err != nil {
		return err
	}
	_, _ = stdout.Write(out)
	return nil
}

// shellExit keeps the guest's exit code, and says nothing more: the command already spoke.
func (e *vmEnv) shellExit(ctx context.Context, prog string, argv []string, stderr io.Writer) int {
	err := e.shell(ctx, argv...)
	var exit interface{ ExitCode() int }
	switch {
	case err == nil:
		return exitOK
	case errors.As(err, &exit) && exit.ExitCode() > 0:
		return exit.ExitCode()
	}
	_, _ = fmt.Fprintf(stderr, "%s vm shell: %v\n", prog, err)
	return vmExitFail
}

func (e *vmEnv) shell(ctx context.Context, argv ...string) error {
	inst, err := e.instance(ctx)
	if err != nil {
		return err
	}
	if inst == nil || inst.Status != "Running" {
		return errors.New("the VM is not running; run `" + vmProg() + " vm start`")
	}
	args := []string{"shell", vmInstance}
	if len(argv) > 0 {
		args = append(append(args, "--"), argv...)
	}
	return e.runner.Interactive(ctx, args...)
}

var vmNotes = []string{
	"an app with network_mode: host uses the VM's network, not the Mac's: its ports do not appear on the Mac, and like every app it reaches no private address you have not opened with vm egress add",
	"the VM user has passwordless sudo inside the guest; the VM is the boundary",
}

type vmStatusReport struct {
	State        string `json:"state"`
	MemoryMiB    int    `json:"memory_mib"`
	CPUs         int    `json:"cpus"`
	DiskGiB      int    `json:"disk_gib"`
	DashboardURL string `json:"dashboard_url"`
	// DashboardBlocked says why the address is withheld.
	DashboardBlocked string `json:"dashboard_blocked,omitempty"`
	// Operation names the lifecycle command in progress. The address is not offered until it ends.
	Operation      string                   `json:"operation,omitempty"`
	OperationSince string                   `json:"operation_since,omitempty"`
	StartingUntil  string                   `json:"starting_until,omitempty"`
	IngressPort    int                      `json:"ingress_port"`
	Forwards       []string                 `json:"forwards"`
	Shares         []string                 `json:"shares"`
	Pending        []string                 `json:"pending_restart"`
	EnvDiffers     []string                 `json:"env_differs,omitempty"`
	DockerSocket   vmDockerStatus           `json:"docker_socket"`
	Network        vmNetworkStatus          `json:"network"`
	Isolation      string                   `json:"isolation"`
	IsolationInfo  []guest.Check            `json:"isolation_checks,omitempty"`
	DiskUsage      string                   `json:"disk_usage,omitempty"`
	ImageOverride  bool                     `json:"image_override"`
	LimaHomeShort  bool                     `json:"lima_home_short"`
	UpgradeBackup  *vmruntime.UpgradeBackup `json:"upgrade_backup,omitempty"`
	Notes          []string                 `json:"notes"`
	// SetupIncomplete means setup never finished; `vm start` resumes it.
	SetupIncomplete bool   `json:"setup_incomplete,omitempty"`
	RecreateAdvised bool   `json:"recreate_advised,omitempty"`
	SetupStage      string `json:"setup_stage,omitempty"`
	Next            string `json:"next,omitempty"`
	Autostart       bool   `json:"autostart,omitempty"`
	MemoryAdvice    string `json:"memory_advice,omitempty"`
	// DesktopTokenPath is where the guest keeps the desktop token, readable by root only.
	DesktopTokenPath string `json:"desktop_token_path"`
	// PortChange is the last automatic port change, until a start keeps its ports.
	PortChange       *vmruntime.PortChange `json:"port_change,omitempty"`
	UnfinishedImport bool                  `json:"unfinished_import,omitempty"`
}

func (e *vmEnv) status(ctx context.Context, jsonOut bool, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	op, busy := vmruntime.CurrentOperation(vmruntime.LifecyclePath(e.dataDir))
	s, err := e.load()
	if err != nil {
		// A first init holds the lock before it has written any settings.
		if busy {
			return writeEarlyStatus(stdout, jsonOut, op)
		}
		return err
	}
	var guardErr error
	if !busy && !e.starting(s) {
		guardErr = e.guardOwn(ctx, io.Discard)
		if s, err = e.load(); err != nil {
			return err
		}
	}
	inst, lookupErr := e.instance(ctx)
	if lookupErr != nil && !busy {
		return lookupErr
	}
	r := vmStatusReport{
		State: "not created", MemoryMiB: s.MemoryMiB, CPUs: s.CPUs, DiskGiB: s.DiskGiB,
		DashboardURL: vmruntime.DashboardURL(s.DashboardPort), IngressPort: s.IngressPort,
		Forwards: []string{fmt.Sprintf("127.0.0.1:%d -> dashboard (%s)", s.DashboardPort, vmruntime.DashboardHost), fmt.Sprintf("127.0.0.1:%d -> app ingress", s.IngressPort)},
		Shares:   shareLines(s, inst != nil && inst.Status == "Running"), Pending: s.Pending(), Isolation: "unknown (VM not running)",
		ImageOverride: lima.ImageOverrideFromEnv() != "", Notes: vmNotes, DesktopTokenPath: vmGuestToken, PortChange: s.PortChange,
		LimaHomeShort: e.limaShort, UpgradeBackup: s.UpgradeBackup,
		Network: networkStatus(s, inst != nil && inst.Status == "Running", lookupErr),
	}
	r.Autostart = e.autostartOn()
	if clashes := e.rangeWarnings(ctx, s); len(clashes) > 0 {
		r.Notes = append(slices.Clone(r.Notes), clashes...)
	}
	if r.Pending == nil {
		r.Pending = []string{}
	}
	if inst != nil && !busy && s.SetupIncomplete() {
		r.SetupIncomplete, r.RecreateAdvised = true, s.RecreateAdvised(lookupEnv)
		if s.Setup != nil {
			r.SetupStage = s.Setup.Stage
		}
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
	meminfo := ""
	if inst != nil && inst.Status == "Running" {
		r.Isolation = "no result"
		if p, perr := e.probeGuest(ctx, vmStatusScript); perr == nil {
			meminfo = p.mem
			r.DiskUsage = dfValues(p.disk)
			if p.hasStatus {
				if st, serr := guest.ParseStatus(p.status, p.boot); serr == nil {
					r.Isolation = st.Result
					r.IsolationInfo = st.Checks
					if !st.Passed() {
						r.Isolation = "fail"
					}
				} else {
					r.Isolation = "unreadable"
				}
			}
		}
	}
	if r.State == "running" && len(openPairs(s)) > 0 {
		guardErr = errors.Join(guardErr, e.ensureWatch())
	}
	if guardErr != nil {
		r.Notes = append(slices.Clone(r.Notes), "the private hosts could not be checked: "+guardErr.Error())
	}
	if err := e.dockerStatus(ctx, &r, s, inst != nil && inst.Status == "Running"); err != nil {
		return err
	}
	if busy || e.starting(s) {
		// A missing record is expected until this start has finished; a failed change or lookup is not.
		r.Network.Unknown = r.Network.Unknown && (lookupErr != nil || s.Applied != nil)
		r.holdFor(op, s, e.starting(s))
	} else {
		e.guardStatus(ctx, &r, s, r.State == "running")
	}
	if r.Operation == "" && r.State == "running" {
		r.MemoryAdvice = e.memoryAdvice(meminfo, s.MemoryMiB, lookupEnv)
	}
	r.Next = vmNext(r)
	if pending, perr := e.importPending(); perr == nil && pending && r.Operation == "" {
		r.UnfinishedImport, r.Next = true, "`"+vmProg()+" vm recover`"
	}
	if r.Operation == "" && r.State == "running" && upgradeUnfinished(r.UpgradeBackup) {
		r.Next = "`" + cliProg + " vm recover`"
	}
	if r.Next == "" && r.Operation == "" && r.State == "running" && !r.SetupIncomplete {
		r.Next = upgradeAdvice(s)
	}
	// Nothing is forwarded unless the VM runs.
	if r.State != "running" {
		r.Forwards = []string{}
	}
	if jsonOut {
		return writeJSONValue(stdout, r)
	}
	_, _ = fmt.Fprintf(stdout, "State:      %s\nMemory:     %d MiB\nCPUs:       %d\nDisk:       %d GiB\nDashboard:  %s\nIsolation:  %s\n", r.State, r.MemoryMiB, r.CPUs, r.DiskGiB, r.dashboardLine(), r.Isolation)
	if r.UnfinishedImport {
		_, _ = fmt.Fprintf(stdout, "Import:     UNFINISHED, apps may be down; run `%s vm recover`\n", vmProg())
	}
	for _, c := range r.IsolationInfo {
		_, _ = fmt.Fprintf(stdout, "  check %-24s %s\n", c.Name, c.Result)
	}
	switch {
	case r.RecreateAdvised:
		_, _ = fmt.Fprintf(stdout, "Setup:      half set up and resuming has not completed it; recreate it with `%s vm recreate`\n", cliProg)
	case r.SetupIncomplete:
		_, _ = fmt.Fprintf(stdout, "Setup:      unfinished; `%s vm start` resumes it\n", cliProg)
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
	for _, line := range r.Network.lines() {
		_, _ = fmt.Fprintln(stdout, line)
	}
	if r.DiskUsage != "" {
		_, _ = fmt.Fprintf(stdout, "Disk use:   %s\n", diskLine(r.DiskUsage))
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
	if r.Autostart {
		_, _ = fmt.Fprintln(stdout, "Autostart:  on")
	}
	if c := r.PortChange; c != nil {
		_, _ = fmt.Fprintf(stdout, "Port change: dashboard %d to %d, apps %d to %d (%s); update bookmarks and run `%s vm login`\n", c.FromDashboard, c.ToDashboard, c.FromIngress, c.ToIngress, c.At, cliProg)
	}
	if r.MemoryAdvice != "" {
		_, _ = fmt.Fprintf(stdout, "Memory tip: %s\n", r.MemoryAdvice)
	}
	if r.Next != "" {
		_, _ = fmt.Fprintf(stdout, "Next:       %s\n", r.Next)
	}
	return nil
}

func (e *vmEnv) set(ctx context.Context, key, value string, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	if key == "time-machine" {
		return e.timeMachine(ctx, value, stdout)
	}
	if key == "package-mirror" {
		return e.setPackageMirror(value, stdout)
	}
	s, err := e.load()
	if err != nil {
		return err
	}
	if key == "docker-socket" {
		return e.setDockerSocket(ctx, value, stdout, lookupEnv)
	}
	if slices.Contains(networkKeys, key) {
		return e.exclusive("set "+key, func() error { return e.setNetwork(ctx, key, value, stdout, lookupEnv) })
	}
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return fmt.Errorf("%s: %q is not a whole number", key, value)
	}
	next := s
	if err := applySetting(&next, key, n); err != nil {
		return err
	}
	l, err := e.limits(lookupEnv)
	if err != nil {
		return err
	}
	if err := next.Validate(l); err != nil {
		return err
	}
	if err := e.checkSetPort(ctx, s, next); err != nil {
		return err
	}
	// Applied again to the file as it is now, so only this key changes.
	if err := e.mutate(func(cur *vmruntime.Settings) error {
		if err := applySetting(cur, key, n); err != nil {
			return err
		}
		return cur.Validate(l)
	}); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "%s set to %d.\n", key, n)
	e.printRestartHint(ctx, stdout)
	if strings.HasSuffix(key, "-port") {
		_, _ = fmt.Fprintln(stdout, "To apply a port now, with a health check and automatic restore, use `"+vmProg()+" ports set --runtime vm`.")
	}
	return nil
}

func (e *vmEnv) setPackageMirror(value string, stdout io.Writer) error {
	v := strings.TrimSpace(value)
	if v == "off" {
		v = ""
	} else if err := guest.CheckPackageMirror(v); err != nil {
		return err
	}
	if err := e.mutate(func(cur *vmruntime.Settings) error {
		cur.PackageMirror = v
		return nil
	}); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "package-mirror set to %s; it applies on the next start. Security updates always come from Ubuntu.\n", cmp.Or(v, "off"))
	return nil
}

func applySetting(s *vmruntime.Settings, key string, n int) error {
	switch key {
	case "memory":
		s.MemoryMiB = n
	case "cpus":
		s.CPUs = n
	case "disk":
		if n < s.DiskGiB {
			return fmt.Errorf("disk can only grow (currently %d GiB)", s.DiskGiB)
		}
		s.DiskGiB = n
	case "dashboard-port":
		s.DashboardPort = n
	case "ingress-port":
		s.IngressPort = n
	case "shares-max":
		if n < 1 || n > lima.SharesCeiling {
			return fmt.Errorf("shares-max must be 1 to %d", lima.SharesCeiling)
		}
		s.SharesMax = n
	case "private-hosts-max":
		if n < 1 || n > vmruntime.PrivateHostsCeiling {
			return fmt.Errorf("private-hosts-max must be 1 to %d", vmruntime.PrivateHostsCeiling)
		}
		s.PrivateHostsMax = n
	case "isolation-recheck":
		if n < guest.MinRecheckSec || n > guest.MaxRecheckSec {
			return fmt.Errorf("isolation-recheck must be %d to %d seconds", guest.MinRecheckSec, guest.MaxRecheckSec)
		}
		s.RecheckSec = n
	default:
		return fmt.Errorf("unknown key %q (memory, cpus, disk, dashboard-port, ingress-port, shares-max, private-hosts-max, docker-socket, isolation-recheck, proxy, no-proxy, ca-file, time-machine, package-mirror)", key)
	}
	return nil
}

func vmHostArch() string {
	if runtime.GOARCH == "amd64" {
		return "x86_64"
	}
	return "aarch64"
}
