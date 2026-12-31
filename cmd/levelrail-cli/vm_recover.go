package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime"
)

var errRestoreNotConfirmed = errors.New("nothing changed; add --yes to restore")

// upgradeUnfinished reports a recorded upgrade that blocks the next one.
func upgradeUnfinished(b *vmruntime.UpgradeBackup) bool {
	// ref: da3d156e1102
	return b != nil && b.Result != vmUpgradeOK && b.Result != vmUpgradeRolledBack
}

type vmRecoverReport struct {
	Unfinished bool                     `json:"unfinished"`
	Upgrade    *vmruntime.UpgradeBackup `json:"upgrade_backup,omitempty"`
	Choices    []string                 `json:"choices,omitempty"`
}

// writeRecoverJSON reports the record as it stands after whatever recover just did.
func (e *vmEnv) writeRecoverJSON(stdout io.Writer) error {
	s, err := e.load()
	if err != nil {
		return err
	}
	r := vmRecoverReport{Unfinished: upgradeUnfinished(s.UpgradeBackup), Upgrade: s.UpgradeBackup}
	if r.Unfinished {
		r.Choices = []string{cliProg + " vm recover --restore --yes", cliProg + " vm recover --keep"}
	}
	return writeJSONValue(stdout, r)
}

// recover gets out of an upgrade that never finished or could not roll back. The backup is never deleted.
func (e *vmEnv) recover(ctx context.Context, f vmFlags, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	if f.restore && f.keep {
		return errors.New("choose one of --restore or --keep")
	}
	// The unpacked archive of a killed import is plain data, secrets included.
	if err := e.removeStaleStaging(); err != nil {
		return fmt.Errorf("remove leftovers of an earlier run: %w", err)
	}
	if handled, err := e.recoverImport(ctx, f, stdout, lookupEnv); handled {
		return err
	}
	if f.jsonOut {
		f.jsonOut = false
		if err := e.recover(ctx, f, io.Discard, lookupEnv); err != nil {
			return err
		}
		return e.writeRecoverJSON(stdout)
	}
	s, err := e.load()
	if err != nil {
		return err
	}
	b := s.UpgradeBackup
	if !upgradeUnfinished(b) {
		_, _ = fmt.Fprintln(stdout, "Nothing to recover: no unfinished upgrade is recorded.")
		return nil
	}
	_, _ = fmt.Fprintf(stdout, "Unfinished upgrade: %s at %s, backup %s in the guest.\n", b.Result, b.At, b.Path)
	if !f.restore && !f.keep {
		_, _ = fmt.Fprintf(stdout, "Nothing was changed. Choose one:\n  %[1]s vm recover --restore --yes   put the backup back; data written since the upgrade is lost\n  %[1]s vm recover --keep            keep what runs now, if the dashboard and isolation check pass\n", cliProg)
		return nil
	}
	if f.restore && !f.yes {
		_, _ = fmt.Fprintln(stdout, "--restore replaces the control plane data with the backup; data written since the upgrade is lost.")
		return errRestoreNotConfirmed
	}
	if e.stepTimeout, err = guestStepTimeout(lookupEnv); err != nil {
		return err
	}
	if err := e.checkLimaHome(); err != nil {
		return err
	}
	if err := e.requireRunning(ctx); err != nil {
		return err
	}
	// Marked first: after recovery the record no longer says this backup mattered.
	if err := e.markBackupKept(ctx, b.Path); err != nil {
		return fmt.Errorf("could not protect the backup %s, nothing was changed: %w", b.Path, err)
	}
	if f.keep {
		return e.recoverKeep(ctx, s, stdout)
	}
	return e.recoverRestore(ctx, s, stdout)
}

func (e *vmEnv) recoverRestore(ctx context.Context, s vmruntime.Settings, stdout io.Writer) error {
	rec := *s.UpgradeBackup
	// Checked before anything is removed: the path comes from a file on disk.
	if !strings.HasPrefix(rec.Path, vmGuestRoot+"/"+vmBackupPrefix) {
		return fmt.Errorf("%q is not an upgrade backup path, nothing was changed", rec.Path)
	}
	if err := e.guestSh(ctx, "sudo", "test", "-d", rec.Path+"/data"); err != nil {
		return fmt.Errorf("the backup data %s/data was not found, nothing was changed: %w", rec.Path, err)
	}
	hadBin, err := e.guestTest(ctx, "-x", rec.Path+"/levelrail.bin")
	if err != nil {
		return fmt.Errorf("nothing was changed: %w", err)
	}
	// A restore must finish once started, or the guest is left between two versions.
	defer holdSignals()()
	ctx = context.WithoutCancel(ctx)
	if err := e.rollback(ctx, s, &rec, hadBin, stdout); err != nil {
		rec.Result = vmUpgradeRollbackFailed
		_ = e.recordUpgrade(&rec)
		return fmt.Errorf("restore failed; the backup is still at %s: %w", rec.Path, err)
	}
	isoErr := e.recheckIsolation(ctx)
	rec.Result = vmUpgradeRolledBack
	recErr := e.recordUpgrade(&rec)
	if isoErr != nil {
		e.failClosed(ctx)
		return errors.Join(fmt.Errorf("restored, but the isolation check did not pass, so the VM was stopped: %w", isoErr), recErr)
	}
	if recErr != nil {
		return recErr
	}
	_, _ = fmt.Fprintf(stdout, "Restored. The backup stays at %s in the guest.\n", rec.Path)
	return nil
}

func (e *vmEnv) recoverKeep(ctx context.Context, s vmruntime.Settings, stdout io.Writer) error {
	rec := *s.UpgradeBackup
	if rec.RestoreStarted {
		return errors.New("a restore was started and did not finish, so what runs now cannot be kept; use --restore. Nothing was changed")
	}
	for _, p := range []string{vmGuestData + vmRestoreSuffix, vmGuestData + vmOldSuffix} {
		found, err := e.guestTest(ctx, "-e", p)
		if err != nil {
			return fmt.Errorf("nothing was changed: %w", err)
		}
		if found {
			return fmt.Errorf("%s shows a restore that did not finish; use --restore. Nothing was changed", p)
		}
	}
	// A failed restore can leave no data dir, and a fresh empty one must not count as healthy.
	if err := e.guestSh(ctx, "sudo", "test", "-d", vmGuestData); err != nil {
		return fmt.Errorf("the control plane data is missing, use --restore; nothing was changed: %w", err)
	}
	deadline := time.Now().Add(vmRollbackGrace)
	dctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	if err := e.waitDashboard(dctx, s.DashboardPort, deadline); err != nil {
		return fmt.Errorf("the dashboard does not answer, so nothing was changed: %w", err)
	}
	// From here a failed check stops the VM, so a second interrupt must not cut that off.
	defer holdSignals()()
	ctx = context.WithoutCancel(ctx)
	if err := e.recheckIsolation(ctx); err != nil {
		e.failClosed(ctx)
		return fmt.Errorf("the isolation check did not pass, so the VM was stopped and nothing was recorded: %w", err)
	}
	rec.Result = vmUpgradeOK
	if err := e.recordUpgrade(&rec); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Kept the running version. The backup stays at %s; later upgrades do not remove it.\n", rec.Path)
	return nil
}
