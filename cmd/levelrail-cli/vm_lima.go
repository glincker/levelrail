package main

import (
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

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/limadist"
)

const (
	progressStepPercent = 10
	bytesPerMiB         = 1 << 20
)

// limaHost is what `vm lima` reads from this machine; tests replace it.
type limaHost struct {
	goos, arch string
	dataDir    func() (string, error)
	lookPath   func(string) (string, error)
	install    func(context.Context, limadist.Options) (string, error)
}

var hostLima = limaHost{
	goos: runtime.GOOS, arch: runtime.GOARCH,
	dataDir: vmDataDir, lookPath: exec.LookPath, install: limadist.Install,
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
	if !vmExperimental(lookupEnv) {
		_, _ = fmt.Fprintf(stderr, "%s vm: experimental. Enable it with APP_VM_EXPERIMENTAL=on.\n", prog)
		return exitUsage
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
