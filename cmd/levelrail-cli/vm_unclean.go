package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// vmStatusBroken is what limactl reports when its helper files and processes disagree.
const vmStatusBroken = "Broken"

func hostProcesses(ctx context.Context) (map[int]string, error) {
	// ref: 0654ae233c0e
	out, err := exec.CommandContext(ctx, "ps", "-axww", "-o", "pid=,command=").Output()
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	return parseProcesses(string(out)), nil
}

func parseProcesses(out string) map[int]string {
	procs := map[int]string{}
	for _, line := range strings.Split(out, "\n") {
		id, cmd, ok := strings.Cut(strings.TrimSpace(line), " ")
		if pid, err := strconv.Atoi(id); ok && err == nil {
			procs[pid] = strings.TrimSpace(cmd)
		}
	}
	return procs
}

func isVMHelper(cmd string) bool {
	return strings.Contains(cmd, "limactl") || strings.Contains(cmd, "qemu-system")
}

// recoverUnclean clears what a crash or power cut left behind with one forced stop. It changes
// nothing while a process of this VM may be alive, and never deletes the VM or its disk.
func (e *vmEnv) recoverUnclean(ctx context.Context, inst *vmInfo, stdout io.Writer) (*vmInfo, error) {
	if e.processes == nil {
		return inst, nil
	}
	stale, err := e.staleHelperFiles(ctx)
	if err != nil {
		return nil, fmt.Errorf("the VM is reported broken and nothing was changed: %w", err)
	}
	_, _ = fmt.Fprintln(stdout, "The VM did not shut down cleanly. Clearing what was left, then starting it.")
	// Removed first: after a restart a saved number can belong to another program, which a forced stop would kill.
	for _, f := range stale {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	if _, err := e.runner.Run(ctx, "stop", "--force", vmInstance); err != nil {
		return nil, err
	}
	after, err := e.instance(ctx)
	if err != nil {
		return nil, err
	}
	if after == nil || after.Status == vmStatusBroken {
		return nil, fmt.Errorf("the VM is still broken after a forced stop; nothing was deleted. Run `%s vm status`, then restart this Mac and try again", cliProg)
	}
	return after, nil
}

// staleHelperFiles returns the process number files, only when none can belong to a live process of this VM.
func (e *vmEnv) staleHelperFiles(ctx context.Context) ([]string, error) {
	procs, err := e.processes(ctx)
	if err != nil {
		return nil, err
	}
	dirs := []string{e.instanceDir()}
	if resolved, err := filepath.EvalSymlinks(e.instanceDir()); err == nil {
		dirs = append(dirs, resolved)
	}
	for pid, cmd := range procs {
		for _, dir := range dirs {
			if isVMHelper(cmd) && strings.Contains(cmd, dir+string(os.PathSeparator)) {
				return nil, fmt.Errorf("a process of this VM is still running (pid %d); run `%s vm stop --force`, then `%s vm start`", pid, cliProg, cliProg)
			}
		}
	}
	files, err := filepath.Glob(filepath.Join(e.instanceDir(), "*.pid"))
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		raw, err := os.ReadFile(f) //nolint:gosec // our private Lima home
		if err != nil {
			return nil, err
		}
		// A file cut short by the power cut names nobody.
		pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if cmd, alive := procs[pid]; err == nil && alive && isVMHelper(cmd) {
			return nil, fmt.Errorf("cannot tell whether process %d belongs to this VM; stop it or restart this Mac, then run `%s vm start`", pid, cliProg)
		}
	}
	return files, nil
}
