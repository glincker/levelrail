package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/vmruntime"
)

// restartVM is `vm stop` then `vm start` under one lifecycle lock, with every check of both.
func (e *vmEnv) restartVM(ctx context.Context, f vmFlags, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	// ref: 1f5e97ed6e3c
	// Refused before the stop, so a typo does not take the server down.
	if f.bin != "" {
		if fi, err := os.Stat(f.bin); err != nil || fi.IsDir() { //nolint:gosec // operator-chosen path
			return fmt.Errorf("control plane binary %s is not readable; nothing was changed", f.bin)
		}
	}
	if err := e.checkLimaHome(); err != nil {
		return err
	}
	// start would refuse after the VM was already stopped.
	if err := e.refuseUnfinishedImport(); err != nil {
		return err
	}
	release, err := e.beginOperation("restart")
	var busy *vmruntime.BusyError
	forced := false
	if f.force && errors.As(err, &busy) {
		if err := e.stopCommand(ctx, true, stdout); err != nil {
			return fmt.Errorf("the VM was not stopped, so it was not started: %w", err)
		}
		forced = true
		release, err = e.beginOperation("restart")
	}
	if err != nil {
		return err
	}
	defer release()
	s, err := e.load()
	if err != nil {
		return err
	}
	pending := s.Pending()
	if !forced {
		if err := e.halt(ctx, f.force, stdout); err != nil {
			return fmt.Errorf("the VM was not stopped, so it was not started: %w", err)
		}
	}
	if err := e.start(ctx, f.bin, false, stdout, lookupEnv); err != nil {
		return err
	}
	if s, err = e.load(); err != nil {
		return err
	}
	left := s.Pending()
	applied := slices.DeleteFunc(pending, func(name string) bool { return slices.Contains(left, name) })
	if len(applied) > 0 {
		_, _ = fmt.Fprintf(stdout, "Applied:    %s\n", strings.Join(applied, ", "))
	}
	return nil
}
