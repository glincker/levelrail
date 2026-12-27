package selfupgrade

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// StepRestorePoint names the single step of a manual restore.
const StepRestorePoint = "restore_point"

// UnitBackupSuffix names the copy of the live unit file that Deps.RestoreUnit
// keeps beside the saved one, so passing that copy back undoes the restore.
const UnitBackupSuffix = ".live"

// ErrUpgradeRunning means an upgrade has not finished, so nothing may be restored.
var ErrUpgradeRunning = errors.New("an upgrade is still running or did not finish")

// RestoreFromPoint puts a restore point's binary (and unit file) back and, when
// the live database was migrated past the point's schema, the database copy too.
// It never restores a database that is still compatible, so nothing is lost
// silently. The result is journaled like any attempt.
func RestoreFromPoint(ctx context.Context, d Deps, rp *RestorePoints, id, attemptID, initiator, currentVersion string) (Attempt, error) {
	a := Attempt{ID: attemptID, FromVersion: currentVersion, Initiator: initiator, Outcome: OutcomeRunning, FromSchema: -1, ToSchema: -1, StartedAt: d.now(), Steps: []StepRecord{}}
	r := &runner{d: d, a: &a, healthTimeout: DefaultHealthTimeout}
	pt, err := rp.Get(id)
	if err != nil {
		return r.finishRefused(err)
	}
	a.ToVersion, a.ToSchema, a.SnapshotAt, a.RestorePointID = pt.Version, pt.Schema, pt.CreatedAt, pt.ID
	if d.Journal != nil {
		if running, _ := d.Journal.Running(); len(running) > 0 {
			return r.finishRefused(ErrUpgradeRunning)
		}
	}
	if !pt.HasBinary {
		return r.finishRefused(errors.New("this restore point holds no binary, so it cannot be restored"))
	}
	if cur, err := d.DBSchema(ctx); err == nil {
		a.FromSchema = cur
	}
	d.audit(ctx, "restore point "+pt.ID+" ("+pt.Version+") restore started")
	err = r.step(StepRestorePoint, func() (string, error) {
		if err := d.Stop(ctx); err != nil {
			_ = d.Start(ctx)
			return "", fmt.Errorf("stop service: %w", err)
		}
		// The running binary is kept until the point is fully in place, so a failure can put it back.
		current := d.BinaryPath + ".pre-restore"
		if err := copyExecutable(d.BinaryPath, current); err != nil {
			_ = d.Start(ctx)
			return "", fmt.Errorf("keep current binary: %w", err)
		}
		keepCurrent := false
		defer func() {
			if !keepCurrent {
				_ = os.Remove(current)
			}
		}()
		unitBackup := rp.UnitPath(pt.ID) + UnitBackupSuffix
		_ = os.Remove(unitBackup) // a stale copy must never be put back
		defer func() { _ = os.Remove(unitBackup) }()
		if err := swapBinary(rp.BinaryPath(pt.ID), d.BinaryPath); err != nil {
			_ = d.Start(ctx)
			return "", fmt.Errorf("restore binary: %w", err)
		}
		// The database is restored last and swaps all or nothing, so the current binary still matches it.
		abort := func(cause error) (string, error) {
			// Rename needs no free space; if it fails the kept copy is the only current binary left.
			if err := os.Rename(current, d.BinaryPath); err != nil {
				keepCurrent = true
				cause = fmt.Errorf("%w, and putting the current binary back failed (kept as %s): %w", cause, current, err)
			}
			if _, serr := os.Stat(unitBackup); serr == nil {
				if err := d.RestoreUnit(ctx, unitBackup); err != nil {
					cause = fmt.Errorf("%w, and putting the current unit file back failed: %w", cause, err)
				}
			}
			if err := d.Start(ctx); err != nil {
				cause = fmt.Errorf("%w, and starting the service failed: %w", cause, err)
			}
			return "", cause
		}
		detail := "binary " + pt.Version + " restored"
		if pt.HasUnit && d.RestoreUnit != nil {
			if err := d.RestoreUnit(ctx, rp.UnitPath(pt.ID)); err != nil {
				return abort(fmt.Errorf("restore unit file: %w", err))
			}
		}
		if a.FromSchema < 0 || a.FromSchema != pt.Schema {
			kept, err := d.RestoreDB(ctx, rp.DBPath(pt.ID))
			if err != nil {
				return abort(fmt.Errorf("restore database: %w", err))
			}
			a.DatabaseRestored = true
			a.RolledBackMinutes = minutesSince(pt.CreatedAt, d.now())
			detail += fmt.Sprintf(", database restored (%d minutes of changes rolled back, replaced database kept as %s)", a.RolledBackMinutes, filepath.Base(kept))
		} else {
			detail += ", database kept: it is already compatible, so no changes were lost"
		}
		if err := d.Start(ctx); err != nil {
			return "", fmt.Errorf("start restored release: %w", err)
		}
		if err := d.WaitHealthy(ctx, DefaultHealthTimeout); err != nil {
			return "", fmt.Errorf("restored release did not become healthy: %w", err)
		}
		return detail + ", release healthy", nil
	})
	if err != nil {
		return r.close(OutcomeFailed, StepRestorePoint, err)
	}
	return r.close(OutcomeRolledBack, "", nil)
}
