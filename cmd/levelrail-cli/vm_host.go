package main

import (
	"context"
	"fmt"
	"io"
	"os/exec"

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/timemachine"
	"github.com/glincker/levelrail/internal/vmruntime/vmranges"
)

func hostCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	// ref: 363d96b5a29a
	return exec.CommandContext(ctx, name, args...).CombinedOutput() //nolint:gosec // fixed tools, argv built here
}

func hostRoutes(ctx context.Context) (string, error) {
	out, err := hostCommand(ctx, "netstat", "-rn", "-f", "inet")
	return string(out), err
}

// rangeWarnings names Mac routes that overlap the addresses the VM uses. An unreadable table says nothing.
func (e *vmEnv) rangeWarnings(ctx context.Context, s vmruntime.Settings) []string {
	if e.routes == nil {
		return nil
	}
	out, err := e.routes(ctx)
	if err != nil {
		return nil
	}
	var warnings []string
	for _, c := range vmranges.Check(vmranges.ParseRoutes(out), s.ToLima().Guest) {
		warnings = append(warnings, c.Message())
	}
	return warnings
}

// timeMachine keeps the VM disk out of Time Machine, or puts it back.
func (e *vmEnv) timeMachine(ctx context.Context, value string, stdout io.Writer) error {
	if e.tmutil == nil {
		return errVMUnsupported
	}
	path := e.limaDir()
	switch value {
	case "include", "exclude":
		if err := timemachine.Set(ctx, e.tmutil, path, value == "exclude"); err != nil {
			return err
		}
		if value == "exclude" {
			_, _ = fmt.Fprintln(stdout, timemachine.Notice)
		} else {
			_, _ = fmt.Fprintln(stdout, "The VM disk is in Time Machine again.")
		}
		return nil
	case "status":
		excluded, err := timemachine.Excluded(ctx, e.tmutil, path)
		if err != nil {
			return err
		}
		state := "included"
		if excluded {
			state = "excluded"
		}
		_, _ = fmt.Fprintf(stdout, "%s: %s\n", path, state)
		return nil
	}
	return fmt.Errorf("time-machine wants include, exclude or status, got %q", value)
}
