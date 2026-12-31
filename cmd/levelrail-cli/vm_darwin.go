//go:build darwin

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/serverready"
	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/leftovers"
	"github.com/glincker/levelrail/internal/vmruntime/limadist"
	"github.com/glincker/levelrail/kit/diskspace"
)

const limactlWaitDelay = 10 * time.Second

type limactlRunner struct {
	bin  string
	home string
}

func (r limactlRunner) cmd(ctx context.Context, args []string) *exec.Cmd {
	c := exec.CommandContext(ctx, r.bin, args...) //nolint:gosec // limactl from our data dir or PATH, fixed argv
	// ssh children can keep the pipes open after limactl is killed, which would hang a timed out check.
	c.WaitDelay = limactlWaitDelay
	// Its own process group, so a terminal Ctrl-C reaches only us and limactl stops when we say.
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// A private Lima home keeps our instance apart from the user's own.
	c.Env = append(os.Environ(), "LIMA_HOME="+r.home)
	return c
}

func (r limactlRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	var out, errb bytes.Buffer
	c := r.cmd(ctx, args)
	c.Stdout, c.Stderr = &out, &errb
	if err := c.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return nil, errLimactlMissing
		}
		msg := strings.TrimSpace(errb.String())
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
		}
		return out.Bytes(), fmt.Errorf("limactl %s: %w: %s", args[0], err, msg)
	}
	return out.Bytes(), nil
}

func (r limactlRunner) Interactive(ctx context.Context, args ...string) error {
	c := r.cmd(ctx, args)
	// An interactive shell must stay in the terminal's foreground group.
	c.SysProcAttr = nil
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := c.Run()
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return errLimactlMissing
	}
	return err
}

// Stream copies stdout straight to w so a large export never sits in memory.
func (r limactlRunner) Stream(ctx context.Context, w io.Writer, args ...string) error {
	var errb bytes.Buffer
	c := r.cmd(ctx, args)
	c.Stdout, c.Stderr = w, &errb
	if err := c.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
		}
		return fmt.Errorf("limactl %s: %w: %s", args[0], err, msg)
	}
	return nil
}

func newVMEnv(lookup func(string) (string, bool)) (*vmEnv, error) { return buildVMEnv(lookup, true) }

// newVMEnvWithoutLima has no runner when Lima is missing, for the commands that only remove files.
func newVMEnvWithoutLima(lookup func(string) (string, bool)) (*vmEnv, error) {
	return buildVMEnv(lookup, false)
}

func buildVMEnv(lookup func(string) (string, bool), needLima bool) (*vmEnv, error) {
	settings, err := vmruntime.DefaultPath()
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	dataDir := filepath.Dir(settings)
	// limactl comes from the data dir (the pinned download) or PATH.
	bin, _, err := limadist.Find(dataDir, exec.LookPath)
	if err != nil && needLima {
		return nil, errLimactlMissing
	}
	found := err == nil
	maxPath, err := vmruntime.SocketPathMax(lookup)
	if err != nil {
		return nil, err
	}
	limaHome, short, err := chooseLimaHome(filepath.Join(dataDir, "lima"), home, vmInstance, maxPath)
	if err != nil {
		return nil, err
	}
	if short {
		if err := ensureLimaHome(limaHome); err != nil {
			return nil, err
		}
	}
	out, err := exec.CommandContext(context.Background(), "sysctl", "-n", "hw.memsize").Output()
	if err != nil {
		return nil, fmt.Errorf("read host memory: %w", err)
	}
	mem, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return nil, err
	}
	env := &vmEnv{
		startWatch:   func() error { return spawnWatch(dataDir) },
		docker:       hostDocker,
		preflight:    func() error { return hostPreflight(lookup) },
		processes:    hostProcesses,
		routes:       hostRoutes,
		tmutil:       hostCommand,
		limaHome:     limaHome,
		limaShort:    short,
		settingsPath: settings,
		dataDir:      dataDir,
		homeDir:      home,
		hostMemMiB:   int(mem / bytesPerMiB),
		hostCPUs:     runtime.NumCPU(),
		arch:         vmHostArch(),
		portFree:     vmPortFree,
		holder:       serverready.LocalTCPHolderName,
		input:        terminalInput,
		freeDisk:     diskspace.Free,
		v6:           hostV6State,
		probe:        httpProbe,
		needsSetup:   httpNeedsSetup,
		sleep:        time.Sleep,
		resolve:      hostResolve,
		ownAddrs:     hostOwnAddrs,
		secretInput:  readHiddenLine,
		awake:        keepAwake,
		pressure:     hostMemoryPressure,
		announce:     systemAnnounce,
		hostLabel:    macModelFamily(context.Background()),
	}
	if found {
		env.runner = limactlRunner{bin: bin, home: limaHome}
	}
	return env, nil
}

// spawnWatch runs `vm watch` in its own session, so it outlives the terminal that started the VM.
func spawnWatch(dataDir string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	_ = leftovers.TrimLog(filepath.Join(dataDir, vmWatchLog), vmLogMaxBytes(os.LookupEnv))
	log, err := os.OpenFile(filepath.Join(dataDir, vmWatchLog), os.O_CREATE|os.O_WRONLY|os.O_APPEND, vmFileMode) //nolint:gosec // our data dir
	if err != nil {
		return err
	}
	defer func() { _ = log.Close() }()
	c := exec.CommandContext(context.Background(), exe, "vm", "watch") //nolint:gosec // our own binary, fixed argv
	c.Env = append(os.Environ(), vmruntime.EnvEnabled+"=on")
	c.Stdout, c.Stderr = log, log
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}

func hostDocker(ctx context.Context, args ...string) ([]byte, error) {
	bin, err := exec.LookPath("docker")
	if err != nil {
		return nil, errDockerCLIMissing
	}
	return exec.CommandContext(ctx, bin, args...).CombinedOutput() //nolint:gosec // docker from PATH, fixed argv
}

// macModelFamily reads the product name from the device tree. Only a known family name is kept,
// so no serial number, user or host name can reach the guest.
func macModelFamily(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, vmProgressTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-r", "-d1", "-n", "product").Output()
	if err != nil {
		return ""
	}
	return productFamily(string(out))
}

func hostMemoryPressure() (int, error) {
	out, err := exec.CommandContext(context.Background(), "sysctl", "-n", "kern.memorystatus_vm_pressure_level").Output()
	if err != nil {
		return 0, fmt.Errorf("read memory pressure: %w", err)
	}
	return strconv.Atoi(strings.TrimSpace(string(out))) //nolint:wrapcheck // the caller only skips the warning
}
