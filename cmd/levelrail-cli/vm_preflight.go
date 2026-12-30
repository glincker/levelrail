package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/macosrt"
)

// Env names and defaults for what VM setup refuses to run without.
const (
	envVMMinFreeGiB   = "APP_VM_PREFLIGHT_MIN_FREE_GIB"
	envVMMinMemoryGiB = "APP_VM_PREFLIGHT_MIN_MEMORY_GIB"
	envVMAllowIntel   = "APP_VM_ALLOW_INTEL"
	defVMMinFreeGiB   = 10
	defVMMinMemoryGiB = 8

	envVMStartWarnFreeGiB = "APP_VM_START_WARN_FREE_GIB"
	envVMStartMinFreeGiB  = "APP_VM_START_MIN_FREE_GIB"
	defVMStartWarnFreeGiB = 10
	defVMStartMinFreeGiB  = 3
	bytesPerGiB           = 1 << 30
)

func envOn(lookup func(string) (string, bool), name string) bool {
	// ref: d0b82c3e95a1
	v, _ := lookup(name)
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "on", "true", "yes":
		return true
	}
	return false
}

// existingDir walks up to a folder that exists, since the data folder is made by init.
func existingDir(dir string) string {
	for {
		if _, err := os.Stat(dir); err == nil || filepath.Dir(dir) == dir {
			return dir
		}
		dir = filepath.Dir(dir)
	}
}

func hostPreflight(lookup func(string) (string, bool)) error {
	d := hostMacDeps(lookup)
	d.DataDir = existingDir(d.DataDir)
	return macosrt.Preflight(d, macosrt.PreflightLimits{ //nolint:wrapcheck // already the message to print
		MinFreeGiB:   minFreeGiB(lookup, defVMMinFreeGiB),
		MinMemoryGiB: envInt(lookup, envVMMinMemoryGiB, defVMMinMemoryGiB),
	})
}

func (e *vmEnv) checkPreflight() error {
	if e.preflight == nil {
		return nil
	}
	return e.preflight()
}

// macNoDocker adds the two ways around a missing Docker on a Mac.
func macNoDocker(err error, goos string, lookup func(string) (string, bool)) error {
	if goos != "darwin" {
		return err
	}
	prog := vmProg()
	return fmt.Errorf("%w\nRun Docker in a private VM with `%s`. %s", err, vmCommand(prog, "init", lookup), macosrt.RemoteHint())
}

// checkStartDisk warns when the Mac is getting full and refuses when the VM disk could not grow. An unreadable value never blocks.
func (e *vmEnv) checkStartDisk(allow bool, w io.Writer, lookup func(string) (string, bool)) error {
	if e.freeDisk == nil {
		return nil
	}
	free, err := e.freeDisk(existingDir(e.dataDir))
	if err != nil || free < 0 {
		return nil
	}
	minGiB := envInt(lookup, envVMStartMinFreeGiB, defVMStartMinFreeGiB)
	warnGiB := envInt(lookup, envVMStartWarnFreeGiB, defVMStartWarnFreeGiB)
	switch gib := free / bytesPerGiB; {
	case gib < int64(minGiB) && !allow:
		// vm reclaim needs a running VM, so it comes after the start.
		return fmt.Errorf("only %d GiB free on this Mac (needs %d, %s): the VM disk grows and a full disk can damage it. Empty the Trash or remove large files, run `%s vm clean`, or start once with --allow-low-disk and then run `%s vm reclaim`", gib, minGiB, envVMStartMinFreeGiB, cliProg, cliProg)
	case gib < int64(warnGiB):
		_, _ = fmt.Fprintf(w, "warning: only %d GiB free on this Mac; free space, or run `%s vm reclaim` and `%s vm clean`.\n", gib, cliProg, cliProg)
	}
	return nil
}

// The levels of kern.memorystatus_vm_pressure_level.
const (
	memoryPressureWarning  = 2
	memoryPressureCritical = 4
)

// warnMemoryPressure explains a slow or stopped VM before it starts. It never refuses.
func (e *vmEnv) warnMemoryPressure(w io.Writer) {
	if e.pressure == nil {
		return
	}
	level, err := e.pressure()
	if err != nil || (level != memoryPressureWarning && level != memoryPressureCritical) {
		return
	}
	s, err := e.load()
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(w, "warning: this Mac is short of memory and the VM takes %d MiB; close some apps, or give it less with `%s vm set memory <MiB>`.\n", s.MemoryMiB, cliProg)
}

// minFreeGiB is one setting for setup and `doctor macos`; the older name still counts.
func minFreeGiB(lookup func(string) (string, bool), def int) int {
	return envInt(lookup, envVMMinFreeGiB, envInt(lookup, envMacMinFreeGiB, def))
}
