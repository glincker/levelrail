package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/restore"
)

// Staging left by a killed import or export holds plain data, secrets included.
var vmStagingPatterns = []string{".vm-import-*", ".vm-export-*", ".vm-volume-*"}

// removeStaleStaging must run under the exclusive lock, so nothing is using these.
func (e *vmEnv) removeStaleStaging() error {
	// ref: 8c1f7d9d5874
	var errs []error
	for _, p := range vmStagingPatterns {
		found, err := filepath.Glob(filepath.Join(e.dataDir, p))
		if err != nil {
			return err
		}
		for _, f := range found {
			errs = append(errs, os.RemoveAll(f))
		}
	}
	return errors.Join(errs...)
}

// importPending says an import was cut off and `vm recover` has work to do.
func (e *vmEnv) importPending() (bool, error) {
	st, err := restore.LoadState(e.dataDir)
	return st != nil, err
}

func (e *vmEnv) restoreGuest(port int) restore.Guest {
	return restore.Guest{
		Run: e.guestRunner,
		User: func(ctx context.Context, argv ...string) ([]byte, error) {
			return e.runner.Run(ctx, append([]string{"shell", vmInstance, "--"}, argv...)...)
		},
		Copy: func(ctx context.Context, host, guestPath string) error {
			_, err := e.runner.Run(ctx, "copy", host, vmInstance+":"+guestPath)
			return err
		},
		Healthy: func(ctx context.Context) error {
			deadline := time.Now().Add(vmRollbackGrace)
			hctx, cancel := context.WithDeadline(ctx, deadline)
			defer cancel()
			return e.waitDashboard(hctx, port, deadline)
		},
		Isolated:   e.recheckIsolation,
		FailClosed: e.failClosed,
		Record:     func(st *restore.State) error { return restore.SaveState(e.dataDir, st) },
		Root:       vmGuestRoot, DataDir: vmGuestData, Unit: vmGuestUnit, UndoTimeout: vmImportUndoTimeout,
	}
}

// recoverImport is the `vm recover` path for a cut off import; handled is false when there is none.
func (e *vmEnv) recoverImport(ctx context.Context, f vmFlags, stdout io.Writer, lookupEnv vmruntime.Lookup) (handled bool, err error) {
	st, err := restore.LoadState(e.dataDir)
	if err != nil || st == nil {
		return err != nil, err
	}
	if f.jsonOut {
		if !f.restore && !f.keep {
			return true, writeJSONValue(stdout, map[string]any{"unfinished": true, "import": st})
		}
		f.jsonOut = false
		if _, err := e.recoverImport(ctx, f, io.Discard, lookupEnv); err != nil {
			return true, err
		}
		pending, err := e.importPending()
		if err != nil {
			return true, err
		}
		return true, writeJSONValue(stdout, map[string]any{"unfinished": pending})
	}
	_, _ = fmt.Fprintf(stdout, "Unfinished import (%s), old data in %s in the VM.\n", st.Step, st.Backup)
	if !f.restore && !f.keep {
		_, _ = fmt.Fprintf(stdout, "Nothing was changed. To put the old data back:\n  %s vm recover --restore --yes\n", cliProg)
		if st.Step == restore.StepSwapped {
			_, _ = fmt.Fprintf(stdout, "To keep the imported data:\n  %s vm recover --keep\n", cliProg)
		}
		return true, nil
	}
	if f.restore && !f.yes {
		return true, errRestoreNotConfirmed
	}
	ctx, release := bootSignals(ctx)
	defer release()
	defer holdSignals()()
	if e.stepTimeout, err = guestStepTimeout(lookupEnv); err != nil {
		return true, err
	}
	if err := e.checkLimaHome(); err != nil {
		return true, err
	}
	s, err := e.load()
	if err != nil {
		return true, err
	}
	inst, err := e.instance(ctx)
	if err != nil {
		return true, err
	}
	if inst == nil {
		_, _ = fmt.Fprintln(stdout, "The VM no longer exists, so the record was removed.")
		return true, restore.SaveState(e.dataDir, nil)
	}
	if err := e.bootForRecovery(ctx, s, inst, stdout, lookupEnv); err != nil {
		return true, err
	}
	g := e.restoreGuest(s.DashboardPort)
	if f.keep {
		err = g.Keep(ctx, *st)
	} else {
		err = g.Undo(ctx, *st)
	}
	if err == nil {
		e.awaitAPI(ctx, s.DashboardPort, stdout)
		_, _ = fmt.Fprintln(stdout, "Recovered.")
	}
	return true, err
}

// bootForRecovery runs the guards of `vm start`, but does not wait for the held server.
func (e *vmEnv) bootForRecovery(ctx context.Context, s vmruntime.Settings, inst *vmInfo, stdout io.Writer, lookupEnv vmruntime.Lookup) (err error) {
	if inst.Status == vmStatusBroken {
		if inst, err = e.recoverUnclean(ctx, inst, stdout); err != nil {
			return err
		}
	}
	booting := inst.Status != "Running"
	if booting {
		if err := e.checkPrivateHosts(ctx, s, stdout); err != nil {
			return err
		}
	}
	// Before the boot, so the socket or a private host is never up unwatched. The VM boots its old
	// config, so what was applied counts as much as what is stored.
	applied := s.Applied != nil && s.Applied.DockerSocket
	if s.DockerSocket || applied || len(s.AllowedPairs()) > 0 || len(openPairs(s)) > 0 {
		if err := e.ensureWatch(); err != nil {
			return fmt.Errorf("could not start the isolation watcher, VM not started: %w", err)
		}
	}
	if !booting {
		return nil
	}
	// Tells the watcher a boot is under way, so it neither gives up nor stops the VM.
	window, err := s.Window(lookupEnv)
	if err != nil {
		return err
	}
	if err := e.markStarting(time.Now().Add(window.Max)); err != nil {
		return err
	}
	defer e.clearStarting()
	if _, err := e.runner.Run(ctx, "start", vmInstance); err != nil {
		e.failClosed(ctx)
		return fmt.Errorf("start the VM: %w", err)
	}
	// Checked again after the mount, so a folder swapped since it was added does not stay shared.
	if _, err := s.PinShares(); err != nil {
		e.failClosed(ctx)
		return fmt.Errorf("%w; the VM was stopped", err)
	}
	return nil
}

// awaitAPI holds "Recovered." back until the server answers, so the next command can reach it.
func (e *vmEnv) awaitAPI(ctx context.Context, port int, stdout io.Writer) {
	deadline := time.Now().Add(vmRollbackGrace)
	wctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	if err := e.waitDashboard(wctx, port, deadline); err != nil {
		_, _ = fmt.Fprintf(stdout, "warning: the server does not answer yet; check `%s vm status`.\n", cliProg)
		return
	}
	e.waitForward(wctx, port)
}
