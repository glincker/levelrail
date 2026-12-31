package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/limadist"
)

const (
	progressStepPercent = 10
	bytesPerMiB         = 1 << 20

	// vmMinLimaVersion matches minimumLimaVersion in the VM template.
	vmMinLimaVersion      = "2.0.0"
	envLimaVersionTimeout = "APP_LIMA_VERSION_TIMEOUT"
	defLimaVersionTimeout = 10 * time.Second
)

// limaHost is what `vm lima` reads from this machine; tests replace it.
type limaHost struct {
	goos, arch string
	dataDir    func() (string, error)
	lookPath   func(string) (string, error)
	install    func(context.Context, limadist.Options) (string, error)
	version    func(ctx context.Context, path string) (string, error)
}

var hostLima = limaHost{
	goos: runtime.GOOS, arch: runtime.GOARCH,
	dataDir: vmDataDir, lookPath: exec.LookPath, install: limadist.Install,
	version: func(ctx context.Context, path string) (string, error) {
		out, err := exec.CommandContext(ctx, path, "--version").Output() //nolint:gosec // the limactl found above
		return string(out), err
	},
}

func vmDataDir() (string, error) {
	// ref: 4b04aa84f750
	settings, err := vmruntime.DefaultPath()
	if err != nil {
		return "", err
	}
	return filepath.Dir(settings), nil
}

type limaStatus struct {
	Installed     bool   `json:"installed"`
	Source        string `json:"source,omitempty"`
	Path          string `json:"path,omitempty"`
	Version       string `json:"pinned_version"`
	DownloadBytes int64  `json:"download_bytes"`
	DownloadURL   string `json:"download_url"`
	PartPath      string `json:"part_path"`
	// InstalledVersion and Age judge the limactl that was found.
	InstalledVersion string       `json:"installed_version,omitempty"`
	Age              limadist.Age `json:"age,omitempty"`
}

func (h limaHost) status(lookupEnv func(string) (string, bool)) (limaStatus, limadist.Options, error) {
	var st limaStatus
	dir, err := h.dataDir()
	if err != nil {
		return st, limadist.Options{}, err
	}
	o, err := limadist.OptionsFromEnv(dir, h.arch, lookupEnv)
	if err != nil {
		return st, o, err
	}
	a, err := limadist.AssetFor(h.arch)
	if err != nil {
		return st, o, err
	}
	address, err := o.URL(a)
	if err != nil {
		return st, o, err
	}
	st = limaStatus{Version: limadist.Version, DownloadBytes: a.Size, DownloadURL: address, PartPath: limadist.PartPath(dir, a)}
	if p, src, ferr := limadist.Find(dir, h.lookPath); ferr == nil {
		st.Installed, st.Source, st.Path = true, string(src), p
		st.Age = limadist.AgeUnknown
		if h.version != nil {
			ctx, cancel := context.WithTimeout(context.Background(), durationEnv(lookupEnv, envLimaVersionTimeout, defLimaVersionTimeout))
			defer cancel()
			if out, verr := h.version(ctx, p); verr == nil {
				st.InstalledVersion, st.Age = limadist.JudgeVersion(out, vmMinLimaVersion)
			}
		}
	}
	return st, o, nil
}

const vmLimaUsage = `Usage:
  %[1]s vm lima status [--json]
  %[1]s vm lima install --yes

Downloads the pinned Lima release into the Levelrail data folder, so the managed VM needs nothing
installed by hand. The archive is checked against a checksum built into this CLI before it is
unpacked. An interrupted download resumes on the next run. A limactl you already have keeps working
without this.

Env: APP_LIMA_DOWNLOAD_BASE (mirror of the release download address; the checksum stays fixed),
APP_LIMA_DOWNLOAD_TIMEOUT (30m), APP_LIMA_DOWNLOAD_STALL_TIMEOUT (60s).

Blocked networks: APP_DOWNLOAD_MIRROR (an https address) is tried first for Lima and the server
binary, as <mirror>/<original host and path>. APP_LIMA_DOWNLOAD_FILE installs a Lima archive you
already have, APP_VM_IMAGE_FILE uses a guest image file you already have. Checksums still apply.
`

func runVMLima(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprintf(stdout, vmLimaUsage, prog)
		return exitOK
	}
	sub, rest := args[0], args[1:]
	if sub != "status" && sub != "install" {
		_, _ = fmt.Fprintf(stderr, "%s vm lima: unknown command %q (status, install)\n", prog, sub)
		return exitUsage
	}
	fs := flag.NewFlagSet(prog+" vm lima "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var jsonOut, yes bool
	if sub == "status" {
		fs.BoolVar(&jsonOut, "json", false, "print the result as JSON")
	} else {
		fs.BoolVar(&yes, "yes", false, "confirm the download")
	}
	if err := fs.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "%s vm lima %s: unexpected argument %q\n", prog, sub, fs.Arg(0))
		return exitUsage
	}
	if !vmEnabled(lookupEnv) {
		return vmGateError(stdout, stderr, jsonOut, vmOffMessage(prog+" vm"))
	}
	if hostLima.goos != "darwin" {
		_, _ = fmt.Fprintf(stderr, "%s vm lima: %v\n", prog, errVMUnsupported)
		return vmExitFail
	}
	st, o, err := hostLima.status(lookupEnv)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s vm lima %s: %v\n", prog, sub, err)
		return vmExitFail
	}
	if sub == "status" {
		if jsonOut {
			if err := writeJSONValue(stdout, st); err != nil {
				_, _ = fmt.Fprintln(stderr, err)
				return vmExitFail
			}
			return exitOK
		}
		if st.Installed {
			_, _ = fmt.Fprintf(stdout, "limactl: %s (%s)\n", st.Path, st.Source)
			if note := limaAgeNote(prog, st); note != "" {
				_, _ = fmt.Fprintln(stdout, note)
			}
		} else {
			_, _ = fmt.Fprintf(stdout, "limactl: not installed; `%s vm lima install` downloads Lima %s\n", prog, st.Version)
		}
		return exitOK
	}
	if !yes {
		_, _ = fmt.Fprintf(stdout, "This downloads Lima %s (%d MiB) from %s and unpacks it under %s.\n", st.Version, mib(st.DownloadBytes), st.DownloadURL, o.DataDir)
		_, _ = fmt.Fprintf(stderr, "%s vm lima install: nothing downloaded; add --yes to confirm\n", prog)
		return exitUsage
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	o.Progress = progressPrinter(stderr, st.Version)
	path, err := hostLima.install(ctx, o)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s vm lima install: %v\n", prog, err)
		return vmExitFail
	}
	_, _ = fmt.Fprintf(stdout, "Lima %s is ready: %s\n", st.Version, path)
	return exitOK
}

var (
	limaPromptInput = terminalInput
	limaPreflight   = hostPreflight
)

func limaAgeNote(prog string, st limaStatus) string {
	switch st.Age {
	case limadist.AgeTooOld:
		return fmt.Sprintf("version %s is older than %s, which the VM needs; `%s vm lima install --yes` downloads %s", st.InstalledVersion, vmMinLimaVersion, prog, st.Version)
	case limadist.AgeBehind:
		return fmt.Sprintf("version %s works; %s is the one this CLI is tested with", st.InstalledVersion, st.Version)
	}
	return ""
}

// refreshOldLima offers the pinned download before init when the found limactl is too old. An unknown
// version never blocks. reload means a new limactl was installed.
func refreshOldLima(prog string, f vmFlags, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) (reload bool, err error) {
	st, _, serr := hostLima.status(lookupEnv)
	if serr != nil || !st.Installed {
		return false, nil
	}
	if st.Age == limadist.AgeBehind {
		_, _ = fmt.Fprintln(stderr, "note: limactl "+limaAgeNote(prog, st))
	}
	if st.Age != limadist.AgeTooOld {
		return false, nil
	}
	_, _ = fmt.Fprintln(stderr, "limactl "+limaAgeNote(prog, st))
	installed, err := offerLima(f, stdout, stderr, lookupEnv)
	if err != nil || installed {
		return installed, err
	}
	return false, fmt.Errorf("limactl %s is too old for the VM; run `%s vm lima install --yes`", st.InstalledVersion, prog)
}

// offerLima installs the pinned Lima for vm init after a yes (or --yes). False keeps the usual error.
func offerLima(f vmFlags, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) (bool, error) {
	// Say why this Mac cannot run the VM before offering to install anything for one.
	if blocked := limaPreflight(lookupEnv); blocked != nil {
		return false, blocked
	}
	var in io.Reader
	if !f.jsonOut {
		in = limaPromptInput(stdout)
	}
	if !f.yes && in == nil {
		return false, nil
	}
	st, o, err := hostLima.status(lookupEnv)
	if err != nil {
		return false, err
	}
	_, _ = fmt.Fprintf(stderr, "The VM needs Lima. This downloads Lima %s (%d MiB) from %s, unpacked under %s.\n", st.Version, mib(st.DownloadBytes), st.DownloadURL, o.DataDir)
	if !f.yes && !askYes(bufio.NewReader(in), stderr, "Download and install it now?") {
		return false, nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	o.Progress = progressPrinter(stderr, st.Version)
	if _, err := hostLima.install(ctx, o); err != nil {
		return false, fmt.Errorf("install Lima: %w", err)
	}
	return true, nil
}

func mib(n int64) int64 { return (n + bytesPerMiB/2) / bytesPerMiB }

// progressPrinter writes one line per step, so logs stay short and a terminal still sees movement.
func progressPrinter(w io.Writer, version string) func(done, total int64) {
	last := int64(-1)
	return func(done, total int64) {
		if total <= 0 {
			return
		}
		step := done * 100 / total / progressStepPercent
		if step == last {
			return
		}
		last = step
		_, _ = fmt.Fprintf(w, "Downloading Lima %s: %d%% (%d of %d MiB)\n", version, done*100/total, mib(done), mib(total))
	}
}
