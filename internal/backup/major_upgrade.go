package backup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

// Major upgrade phases, in order. A failure at or after phaseWipe is rolled
// back from the snapshot taken in phaseSnapshot, up to the handover phases: from there apps may
// already write to the database, so it is only ever settled forward.
const (
	phasePreflight = "preflight"
	phaseSuspend   = "suspend"
	phaseSnapshot  = "snapshot"
	phaseDump      = "dump"
	phaseWipe      = "wipe"
	phaseUpgrade   = "upgrade"
	phaseRestore   = "restore"
	phaseVerify    = "verify"
	phaseRollback  = "rollback"
	phaseDone      = "done"

	phaseHandover         = "handover"
	phaseRollbackHandover = "rollback_handover"
)

const (
	postgresDataMount        = "/var/lib/postgresql/data"
	pgDumpCompleteMarker     = "PostgreSQL database dump complete"
	defaultUpgradeWait       = 5 * time.Minute
	defaultUpgradePoll       = time.Second
	snapshotSrcMount         = "/src"
	snapshotDstMount         = "/dst"
	upgradeSourceNamePattern = "db-%s-upgrade-src-%s"
)

// pgTableCountsSQL prints one "table=rows" list for every public table, used
// to compare the old cluster with the restored one.
const pgTableCountsSQL = `SELECT coalesce(string_agg(table_name || '=' || (xpath('/row/c/text()', query_to_xml(format('select count(*) as c from %I.%I', table_schema, table_name), false, true, '')))[1]::text, ',' ORDER BY table_name), '') FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE';`

// MajorUpgradeStore is the store surface MajorUpgradeRunner needs.
type MajorUpgradeStore interface {
	GetDesiredDatabase(ctx context.Context, name string) (*store.DesiredDatabase, error)
	SaveDesiredDatabase(ctx context.Context, d store.DesiredDatabase) error
	UpdateDatabaseSuspended(ctx context.Context, name string, suspended bool) error
	StartMajorUpgrade(ctx context.Context, u store.MajorUpgrade) error
	ReopenMajorUpgradeForRollback(ctx context.Context, u store.MajorUpgrade) error
	UpdateMajorUpgradePhase(ctx context.Context, id, phase, snapshotVolume string) error
	FinishMajorUpgrade(ctx context.Context, id, status, errMsg, finishedAt string) error
	GetMajorUpgrade(ctx context.Context, id string) (store.MajorUpgrade, error)
	ListRunningMajorUpgrades(ctx context.Context) ([]store.MajorUpgrade, error)
	ClearMajorUpgradeSnapshot(ctx context.Context, id string) error
}

// VolumeRuntime is docker.Runtime plus volume removal.
type VolumeRuntime interface {
	docker.Runtime
	RemoveVolume(ctx context.Context, name string) error
}

// MajorUpgradeRunner upgrades a managed Postgres, MySQL or MariaDB database
// across a major version by dump and restore. The old data volume is never rewritten in
// place: it is copied to a snapshot volume first, the dump is taken from the
// snapshot, and any failure after the live volume is wiped restores the
// snapshot and the old version.
type MajorUpgradeRunner struct {
	Store    MajorUpgradeStore
	Runtime  VolumeRuntime
	Dumper   Dumper
	Restorer Restorer
	// Secrets resolves the owner password; only MySQL and MariaDB need it.
	Secrets SecretsResolver
	Nudge   func()
	Now     func() time.Time
	WorkDir string
	Logger  *slog.Logger
	// Wait bounds each wait for a container to stop, start or accept
	// connections; Poll is the interval between checks.
	Wait time.Duration
	Poll time.Duration

	// active holds the names of databases whose volumes this process is changing.
	active sync.Map
}

// claim keeps a second upgrade, rollback or recovery off the same volumes.
func (r *MajorUpgradeRunner) claim(name string) (release func(), err error) {
	if _, busy := r.active.LoadOrStore(name, struct{}{}); busy {
		return nil, fmt.Errorf("an upgrade or rollback of database %q is already running", name)
	}
	return func() { r.active.Delete(name) }, nil
}

// claimUpgrade reads the upgrade again once the database is held, so a snapshot discarded in
// between is never rolled back to.
func (r *MajorUpgradeRunner) claimUpgrade(ctx context.Context, id string) (store.MajorUpgrade, func(), error) {
	u, err := r.Store.GetMajorUpgrade(ctx, id)
	if err != nil {
		return u, nil, fmt.Errorf("load upgrade %q: %w", id, err)
	}
	release, err := r.claim(u.DatabaseName)
	if err != nil {
		return u, nil, err
	}
	if u, err = r.Store.GetMajorUpgrade(ctx, id); err != nil {
		release()
		return u, nil, fmt.Errorf("load upgrade %q: %w", id, err)
	}
	return u, release, nil
}

type upgradeRun struct {
	id, name, container, dataVolume string
	engine                          string
	from, to                        string
	snapshot                        string
	suspended, wiped                bool
	// handedOver means apps may be writing to the data; versionSaved that the desired version matches it.
	handedOver, versionSaved bool
}

// RunMajorUpgrade runs the upgrade of databaseName to toVersion and records
// every phase under historyID. It returns the failure, if any, after the
// rollback has run.
func (r *MajorUpgradeRunner) RunMajorUpgrade(ctx context.Context, historyID, databaseName, toVersion string) error {
	// spec: 7142a622a666
	release, err := r.claim(databaseName)
	if err != nil {
		return err
	}
	defer release()
	desired, err := r.Store.GetDesiredDatabase(ctx, databaseName)
	if err != nil {
		return fmt.Errorf("load database %q: %w", databaseName, err)
	}
	run := &upgradeRun{
		engine: desired.Engine,
		id:     historyID, name: databaseName, container: "db-" + databaseName, dataVolume: "db-" + databaseName + "-data",
		from: desired.Version, to: toVersion,
	}
	if err := r.Store.StartMajorUpgrade(ctx, store.MajorUpgrade{
		ID: historyID, DatabaseName: databaseName, FromVersion: desired.Version, ToVersion: toVersion,
		StartedAt: r.now().UTC().Format(time.RFC3339),
	}); err != nil {
		return fmt.Errorf("start major upgrade history %q: %w", historyID, err)
	}

	runErr := r.upgrade(ctx, run, desired)
	if runErr == nil {
		return r.finishSettled(historyID, store.BackupStatusSucceeded, "")
	}

	bg := context.WithoutCancel(ctx)
	if run.handedOver {
		return r.failHandover(run, runErr)
	}
	if !run.wiped {
		r.abortBeforeWipe(bg, run)
		if ferr := r.finishSettled(historyID, store.BackupStatusFailed, runErr.Error()); ferr != nil {
			return errors.Join(runErr, ferr)
		}
		return runErr
	}
	if rbErr := r.rollbackToSnapshot(bg, run); rbErr != nil {
		msg := fmt.Sprintf("%v; ROLLBACK FAILED: the pre-upgrade data is intact in volume %q: %v", runErr, run.snapshot, rbErr)
		r.failRollback(run, msg, rbErr)
		return errors.New(msg)
	}
	msg := fmt.Sprintf("%v; rolled back to version %s", runErr, run.from)
	if ferr := r.finishSettled(historyID, store.MajorUpgradeStatusRolledBack, msg); ferr != nil {
		return errors.Join(errors.New(msg), ferr)
	}
	return errors.New(msg)
}

func (r *MajorUpgradeRunner) upgrade(ctx context.Context, run *upgradeRun, desired *store.DesiredDatabase) error {
	if database.IsMySQLFamily(run.engine) {
		return r.upgradeMySQL(ctx, run, desired)
	}
	if err := r.phase(ctx, run, phasePreflight); err != nil {
		return err
	}
	if err := checkDiskSpace(resolveWorkDir(r.WorkDir)); err != nil {
		return err
	}
	if err := r.checkTargetImage(ctx, run); err != nil {
		return err
	}

	if err := r.takeOffline(ctx, run); err != nil {
		return err
	}

	if err := r.phase(ctx, run, phaseDump); err != nil {
		return err
	}
	dumpPath, wantCounts, err := r.dumpFromSnapshot(ctx, run)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(dumpPath) }()

	if err := r.checkOffline(ctx, run); err != nil {
		return err
	}
	if err := r.phase(ctx, run, phaseWipe); err != nil {
		return err
	}
	run.wiped = true
	if err := r.wipeVolume(ctx, run.dataVolume); err != nil {
		return err
	}

	if err := r.phase(ctx, run, phaseUpgrade); err != nil {
		return err
	}
	next := *desired
	next.Version = run.to
	if err := r.Store.SaveDesiredDatabase(ctx, next); err != nil {
		return fmt.Errorf("set database version %q: %w", run.to, err)
	}
	if err := r.Store.UpdateDatabaseSuspended(ctx, run.name, false); err != nil {
		return fmt.Errorf("unsuspend database %q: %w", run.name, err)
	}
	run.suspended = false
	r.nudge()
	if err := r.waitContainerRunning(ctx, run, run.to); err != nil {
		return err
	}

	if err := r.phase(ctx, run, phaseRestore); err != nil {
		return err
	}
	f, err := os.Open(dumpPath) //nolint:gosec // path created by this runner in the work dir
	if err != nil {
		return fmt.Errorf("open dump: %w", err)
	}
	defer func() { _ = f.Close() }()
	if err := r.Restorer.Restore(ctx, store.EnginePostgres, run.container, f); err != nil {
		return fmt.Errorf("restore into version %s: %w", run.to, err)
	}

	if err := r.phase(ctx, run, phaseVerify); err != nil {
		return err
	}
	if err := r.verify(ctx, run, wantCounts); err != nil {
		return err
	}
	run.handedOver, run.versionSaved = true, true
	// Verified and in use: a failed phase write must not turn into a rollback.
	if err := r.retry(ctx, func() error { return r.phase(ctx, run, phaseHandover) }); err != nil {
		r.log().Error("backup: major upgrade: record handover failed", slog.String("upgrade", run.id), slog.String("error", err.Error()))
	}
	return nil
}

// checkOffline runs right before a wipe: anything that started the database since the snapshot
// may have written data the snapshot does not hold.
func (r *MajorUpgradeRunner) checkOffline(ctx context.Context, run *upgradeRun) error {
	desired, err := r.Store.GetDesiredDatabase(ctx, run.name)
	if err != nil {
		return fmt.Errorf("load database %q: %w", run.name, err)
	}
	if !desired.Suspended {
		return fmt.Errorf("database %q was started while it was being worked on: its data was left alone", run.name)
	}
	return r.waitContainerGone(ctx, run.container)
}

// handOver gives the finished data volume to the managed database on version. The phase is
// recorded first, so a restart from here on settles forward and never rewrites the volume.
func (r *MajorUpgradeRunner) handOver(ctx context.Context, run *upgradeRun, version, phase string) error {
	if err := r.retry(ctx, func() error { return r.phase(ctx, run, phase) }); err != nil {
		return err
	}
	run.handedOver = true
	if err := r.retry(ctx, func() error {
		// Reloaded, so a setting changed while the upgrade ran is not overwritten.
		current, err := r.Store.GetDesiredDatabase(ctx, run.name)
		if err != nil {
			return fmt.Errorf("load database %q: %w", run.name, err)
		}
		run.engine = current.Engine
		if current.Version == version {
			return nil
		}
		next := *current
		next.Version = version
		if err := r.Store.SaveDesiredDatabase(ctx, next); err != nil {
			return fmt.Errorf("set database version %q: %w", version, err)
		}
		return nil
	}); err != nil {
		return err
	}
	run.versionSaved = true
	if err := r.retry(ctx, func() error { return r.Store.UpdateDatabaseSuspended(ctx, run.name, false) }); err != nil {
		return fmt.Errorf("unsuspend database %q: %w", run.name, err)
	}
	run.suspended = false
	r.nudge()
	return r.waitContainerRunning(ctx, run, version)
}

// failHandover records a problem after the handover. Nothing is rolled back: that would drop writes.
func (r *MajorUpgradeRunner) failHandover(run *upgradeRun, cause error) error {
	err := fmt.Errorf("the data was moved and checked, but the database was not confirmed running: %w; nothing was rolled back, check its logs, or roll back by hand to snapshot %q", cause, run.snapshot)
	return errors.Join(err, r.closeFailed(run, err.Error(), cause))
}

// closeFailed records a failure. While the volume and the desired version may not match, the
// attempt stays open with the reason on it: starts and deletes stay refused and the next boot
// settles it. A deleted database or an empty snapshot leaves nothing to settle.
func (r *MajorUpgradeRunner) closeFailed(run *upgradeRun, msg string, cause error) error {
	unsettled := (run.wiped || run.handedOver) && !run.versionSaved
	if !unsettled || errors.Is(cause, store.ErrDatabaseNotFound) || errors.Is(cause, errSnapshotEmpty) {
		return r.finishSettled(run.id, store.BackupStatusFailed, msg)
	}
	msg += "; the database stays stopped, restart the control plane to try again"
	ctx := context.Background()
	return r.retry(ctx, func() error {
		return r.Store.FinishMajorUpgrade(ctx, run.id, store.BackupStatusRunning, msg, "")
	})
}

// retry repeats a write or read until it works or the wait bound passes.
func (r *MajorUpgradeRunner) retry(ctx context.Context, fn func() error) error {
	deadline := time.Now().Add(r.wait())
	for {
		err := fn()
		if err == nil || errors.Is(err, store.ErrDatabaseNotFound) || errors.Is(err, store.ErrMajorUpgradeNotFound) || !time.Now().Before(deadline) {
			return err
		}
		if serr := sleepCtx(ctx, r.poll()); serr != nil {
			return errors.Join(err, serr)
		}
	}
}

// finishSettled retries while the process lives: a finished attempt left open would be settled
// again on restart, and from an early phase that wipes live data.
func (r *MajorUpgradeRunner) finishSettled(id, status, msg string) error {
	for logged := false; ; logged = true {
		err := r.finish(id, status, msg)
		if err == nil || errors.Is(err, store.ErrMajorUpgradeNotFound) {
			return err
		}
		if !logged {
			r.log().Error("backup: major upgrade: record result failed, retrying", slog.String("upgrade", id), slog.String("status", status), slog.String("error", err.Error()))
		}
		time.Sleep(r.poll())
	}
}

// takeOffline suspends the database and copies its data volume to the rollback snapshot.
func (r *MajorUpgradeRunner) takeOffline(ctx context.Context, run *upgradeRun) error {
	if err := r.phase(ctx, run, phaseSuspend); err != nil {
		return err
	}
	if err := r.Store.UpdateDatabaseSuspended(ctx, run.name, true); err != nil {
		return fmt.Errorf("suspend database %q: %w", run.name, err)
	}
	run.suspended = true
	r.nudge()
	if err := r.waitContainerGone(ctx, run.container); err != nil {
		return err
	}

	if err := r.phase(ctx, run, phaseSnapshot); err != nil {
		return err
	}
	run.snapshot = fmt.Sprintf("db-%s-data-pre%s-%s", run.name, majorLabel(run.from), shortID(run.id))
	if err := r.Runtime.EnsureVolume(ctx, run.snapshot); err != nil {
		return fmt.Errorf("create snapshot volume %q: %w", run.snapshot, err)
	}
	if err := r.Store.UpdateMajorUpgradePhase(ctx, run.id, phaseSnapshot, run.snapshot); err != nil {
		return fmt.Errorf("record snapshot volume: %w", err)
	}
	if err := r.copyVolume(ctx, run.dataVolume, run.snapshot); err != nil {
		return fmt.Errorf("snapshot data volume: %w", err)
	}
	return nil
}

// checkTargetImage creates (and removes) a container from the target image so
// a version that does not exist fails before the database is taken offline.
func (r *MajorUpgradeRunner) checkTargetImage(ctx context.Context, run *upgradeRun) error {
	id, err := r.Runtime.Create(ctx, docker.ContainerSpec{
		Name: fmt.Sprintf("db-%s-upgrade-img-%s", run.name, shortID(run.id)), Image: database.ImageRef(run.engine, run.to),
		Command: []string{"true"},
	})
	if err != nil {
		return fmt.Errorf("target image %s is not available: %w", database.ImageRef(run.engine, run.to), err)
	}
	if err := r.Runtime.Remove(ctx, id, true); err != nil {
		return fmt.Errorf("remove image check container: %w", err)
	}
	return nil
}

func (r *MajorUpgradeRunner) phase(ctx context.Context, run *upgradeRun, name string) error {
	if err := r.Store.UpdateMajorUpgradePhase(ctx, run.id, name, ""); err != nil {
		return fmt.Errorf("record phase %q: %w", name, err)
	}
	return nil
}

func (r *MajorUpgradeRunner) abortBeforeWipe(ctx context.Context, run *upgradeRun) {
	if err := r.removeHelpers(ctx, run); err != nil {
		r.log().Warn("backup: major upgrade: helper container left behind", slog.String("database", run.name), slog.String("error", err.Error()))
	}
	if run.suspended {
		if err := r.Store.UpdateDatabaseSuspended(ctx, run.name, false); err != nil {
			r.log().Error("backup: major upgrade: unsuspend after abort failed", slog.String("database", run.name), slog.String("error", err.Error()))
		}
		r.nudge()
	}
	if run.snapshot != "" {
		if err := r.Runtime.RemoveVolume(ctx, run.snapshot); err != nil {
			r.log().Warn("backup: major upgrade: snapshot volume left behind", slog.String("volume", run.snapshot), slog.String("error", err.Error()))
			return
		}
		if err := r.Store.ClearMajorUpgradeSnapshot(ctx, run.id); err != nil {
			r.log().Error("backup: major upgrade: clear snapshot record after abort failed", slog.String("upgrade", run.id), slog.String("error", err.Error()))
		}
	}
}

// rollbackToSnapshot puts the snapshot back as the live data volume and the
// old version back in desired state. Safe to repeat.
func (r *MajorUpgradeRunner) rollbackToSnapshot(ctx context.Context, run *upgradeRun) error {
	// Both are tried each round: a failed phase write must not leave the database running.
	if err := r.retry(ctx, func() error {
		phaseErr := r.phase(ctx, run, phaseRollback)
		if err := r.Store.UpdateDatabaseSuspended(ctx, run.name, true); err != nil {
			return errors.Join(phaseErr, fmt.Errorf("suspend database %q: %w", run.name, err))
		}
		r.nudge()
		return phaseErr
	}); err != nil {
		return err
	}
	if err := r.waitContainerGone(ctx, run.container); err != nil {
		return err
	}
	if err := r.removeHelpers(ctx, run); err != nil {
		return err
	}
	desired, err := r.Store.GetDesiredDatabase(ctx, run.name)
	if err != nil {
		return fmt.Errorf("load database %q: %w", run.name, err)
	}
	run.engine = desired.Engine
	if err := r.checkSnapshotHasFiles(ctx, run); err != nil {
		return err
	}
	if err := r.checkOffline(ctx, run); err != nil {
		return err
	}
	run.wiped = true
	if err := r.wipeVolume(ctx, run.dataVolume); err != nil {
		return err
	}
	if err := r.copyVolume(ctx, run.snapshot, run.dataVolume); err != nil {
		return fmt.Errorf("copy snapshot back: %w", err)
	}
	return r.handOver(ctx, run, run.from, phaseRollbackHandover)
}

// Rollback undoes a finished upgrade by restoring its snapshot. Writes made
// since the upgrade are lost.
func (r *MajorUpgradeRunner) Rollback(ctx context.Context, upgradeID string) error {
	u, release, err := r.claimUpgrade(ctx, upgradeID)
	if err != nil {
		return err
	}
	defer release()
	if u.Status == store.BackupStatusRunning {
		return fmt.Errorf("upgrade %q is still running", upgradeID)
	}
	if u.SnapshotVolume == "" {
		return fmt.Errorf("upgrade %q has no rollback snapshot (it was discarded or never taken)", upgradeID)
	}
	run := &upgradeRun{
		id: u.ID, name: u.DatabaseName, container: "db-" + u.DatabaseName, dataVolume: "db-" + u.DatabaseName + "-data",
		from: u.FromVersion, to: u.ToVersion, snapshot: u.SnapshotVolume,
	}
	desired, err := r.Store.GetDesiredDatabase(ctx, run.name)
	if err != nil {
		return fmt.Errorf("load database %q: %w", run.name, err)
	}
	run.engine = desired.Engine
	check := r.checkSnapshotHasFiles
	if database.IsMySQLFamily(run.engine) {
		check = r.checkSnapshotLogin
	}
	if err := check(ctx, run); err != nil {
		return r.refuseRollback(ctx, u, err)
	}
	if err := r.Store.ReopenMajorUpgradeForRollback(ctx, u); err != nil {
		return r.refuseRollback(ctx, u, err)
	}
	if err := r.rollbackToSnapshot(ctx, run); err != nil {
		r.failRollback(run, "ROLLBACK FAILED: "+err.Error(), err)
		return err
	}
	return r.finishSettled(u.ID, store.MajorUpgradeStatusRolledBack, "rolled back to version "+u.FromVersion+" by an operator")
}

// refuseRollback keeps the attempt's status and puts the reason in its error, the only place the
// caller looks: the request was answered before the snapshot could be checked.
func (r *MajorUpgradeRunner) refuseRollback(ctx context.Context, u store.MajorUpgrade, cause error) error {
	err := fmt.Errorf("rollback refused, nothing was changed: %w", cause)
	return errors.Join(err, r.Store.FinishMajorUpgrade(ctx, u.ID, u.Status, err.Error(), u.FinishedAt))
}

func (r *MajorUpgradeRunner) failRollback(run *upgradeRun, msg string, cause error) {
	if err := r.closeFailed(run, msg, cause); err != nil {
		r.log().Error("backup: major upgrade: record failed rollback", slog.String("upgrade", run.id), slog.String("error", err.Error()))
	}
}

// DiscardSnapshot deletes an upgrade's rollback snapshot volume.
func (r *MajorUpgradeRunner) DiscardSnapshot(ctx context.Context, upgradeID string) error {
	u, release, err := r.claimUpgrade(ctx, upgradeID)
	if err != nil {
		return err
	}
	defer release()
	if u.Status == store.BackupStatusRunning {
		return fmt.Errorf("upgrade %q is still running", upgradeID)
	}
	if u.SnapshotVolume == "" {
		return nil
	}
	if err := r.Runtime.RemoveVolume(ctx, u.SnapshotVolume); err != nil {
		return fmt.Errorf("remove snapshot volume %q: %w", u.SnapshotVolume, err)
	}
	return r.Store.ClearMajorUpgradeSnapshot(ctx, upgradeID)
}

// RecoverInterrupted settles upgrades left running by a control plane restart:
// before the wipe it unsuspends the database, after it it rolls back.
func (r *MajorUpgradeRunner) RecoverInterrupted(ctx context.Context) {
	running, err := r.Store.ListRunningMajorUpgrades(ctx)
	if err != nil {
		r.log().Error("backup: major upgrade recovery: list failed", slog.String("error", err.Error()))
		return
	}
	for _, u := range running {
		current, release, err := r.claimUpgrade(ctx, u.ID)
		if err != nil {
			// Usually held by this process, so it was not interrupted.
			r.log().Warn("backup: major upgrade recovery: skipped", slog.String("upgrade", u.ID), slog.String("error", err.Error()))
			continue
		}
		// Finished since the list was read: settling it again could wipe live data.
		if current.Status == store.BackupStatusRunning {
			r.settleInterrupted(ctx, current)
		}
		release()
	}
}

func (r *MajorUpgradeRunner) settleInterrupted(ctx context.Context, u store.MajorUpgrade) {
	run := &upgradeRun{
		id: u.ID, name: u.DatabaseName, container: "db-" + u.DatabaseName, dataVolume: "db-" + u.DatabaseName + "-data",
		from: u.FromVersion, to: u.ToVersion, snapshot: u.SnapshotVolume, suspended: true,
	}
	interrupted := fmt.Sprintf("interrupted by a control plane restart during phase %q", u.Phase)
	switch u.Phase {
	case phaseHandover:
		if err := r.handOver(ctx, run, u.ToVersion, phaseHandover); err != nil {
			_ = r.failHandover(run, fmt.Errorf("%s: %w", interrupted, err))
			return
		}
		_ = r.finishSettled(u.ID, store.BackupStatusSucceeded, "")
	case phaseRollbackHandover:
		if err := r.handOver(ctx, run, u.FromVersion, phaseRollbackHandover); err != nil {
			r.failRollback(run, fmt.Sprintf("%s: the old data is back but the database was not confirmed running: %v", interrupted, err), err)
			return
		}
		_ = r.finishSettled(u.ID, store.MajorUpgradeStatusRolledBack, interrupted+"; rolled back to version "+u.FromVersion)
	case phaseWipe, phaseUpgrade, phaseRestore, phaseVerify, phaseRollback:
		if run.snapshot == "" {
			_ = r.finishSettled(u.ID, store.BackupStatusFailed, interrupted+" and no snapshot exists: restore from a backup")
			return
		}
		run.wiped = true
		if err := r.rollbackToSnapshot(ctx, run); err != nil {
			r.failRollback(run, fmt.Sprintf("%s; ROLLBACK FAILED, the pre-upgrade data is intact in volume %q: %v", interrupted, run.snapshot, err), err)
			return
		}
		_ = r.finishSettled(u.ID, store.MajorUpgradeStatusRolledBack, interrupted+"; rolled back to version "+u.FromVersion)
	default:
		r.abortBeforeWipe(ctx, run)
		_ = r.finishSettled(u.ID, store.BackupStatusFailed, interrupted)
	}
}

func (r *MajorUpgradeRunner) dumpFromSnapshot(ctx context.Context, run *upgradeRun) (path, counts string, err error) {
	srcName := fmt.Sprintf(upgradeSourceNamePattern, run.name, shortID(run.id))
	env := map[string]string{"POSTGRES_USER": run.name, "POSTGRES_PASSWORD": "unused-existing-data-dir"}
	if database.PostgresNeedsPGDATA(run.from) {
		env["PGDATA"] = postgresDataMount
	}
	id, err := r.Runtime.Create(ctx, docker.ContainerSpec{
		Name: srcName, Image: database.ImageRef(store.EnginePostgres, run.from), Env: env,
		Volumes: []docker.VolumeMount{{Name: run.snapshot, ContainerPath: postgresDataMount}},
	})
	if err != nil {
		return "", "", fmt.Errorf("create source container: %w", err)
	}
	defer func() {
		cctx := context.WithoutCancel(ctx)
		if err := r.Runtime.Stop(cctx, id, 30*time.Second); err != nil {
			r.log().Warn("backup: major upgrade: stop temp source container failed", slog.String("container_id", id), slog.String("error", err.Error()))
		}
		if err := r.Runtime.Remove(cctx, id, true); err != nil {
			r.log().Warn("backup: major upgrade: temp source container left behind with its snapshot volume", slog.String("container_id", id), slog.String("error", err.Error()))
		}
	}()
	if err := r.Runtime.Start(ctx, id); err != nil {
		return "", "", fmt.Errorf("start source container: %w", err)
	}
	if err := r.waitSQL(ctx, srcName); err != nil {
		return "", "", fmt.Errorf("old cluster on the snapshot did not start: %w", err)
	}
	if counts, err = r.tableCounts(ctx, srcName); err != nil {
		return "", "", fmt.Errorf("count rows in the old cluster: %w", err)
	}

	dir := resolveWorkDir(r.WorkDir)
	f, err := os.CreateTemp(dir, "major-upgrade-*.sql")
	if err != nil {
		return "", "", fmt.Errorf("create dump file: %w", err)
	}
	path = f.Name()
	defer func() {
		_ = f.Close()
		if err != nil {
			_ = os.Remove(path)
		}
	}()
	rc, err := r.Dumper.Dump(ctx, store.EnginePostgres, srcName)
	if err != nil {
		return "", "", fmt.Errorf("dump old cluster: %w", err)
	}
	defer func() { _ = rc.Close() }()
	if _, err = io.Copy(f, rc); err != nil {
		return "", "", fmt.Errorf("dump old cluster: %w", err)
	}
	if err = dumpIsComplete(f); err != nil {
		return "", "", err
	}
	return path, counts, nil
}

func dumpIsComplete(f *os.File) error {
	buf, err := readTail(f, 512)
	if err != nil {
		return err
	}
	if !bytes.Contains(buf, []byte(pgDumpCompleteMarker)) {
		return errors.New("dump of the old cluster is truncated: missing the pg_dump completion marker")
	}
	return nil
}

func readTail(f *os.File, tail int64) ([]byte, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat dump: %w", err)
	}
	if info.Size() < tail {
		tail = info.Size()
	}
	buf := make([]byte, tail)
	if _, err := f.ReadAt(buf, info.Size()-tail); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("read dump tail: %w", err)
	}
	return buf, nil
}

func (r *MajorUpgradeRunner) verify(ctx context.Context, run *upgradeRun, wantCounts string) error {
	out, err := r.execSQL(ctx, run.container, "SHOW server_version_num;")
	if err != nil {
		return fmt.Errorf("read server version: %w", err)
	}
	num, perr := strconv.Atoi(strings.TrimSpace(out))
	wantMajor, _ := strconv.Atoi(majorLabel(run.to))
	if perr != nil || num/10000 != wantMajor {
		return fmt.Errorf("restored server reports version %q, expected major %d", strings.TrimSpace(out), wantMajor)
	}
	got, err := r.tableCounts(ctx, run.container)
	if err != nil {
		return fmt.Errorf("count rows after restore: %w", err)
	}
	if got != wantCounts {
		return fmt.Errorf("row counts differ after restore: before %q, after %q", wantCounts, got)
	}
	return nil
}

func (r *MajorUpgradeRunner) tableCounts(ctx context.Context, container string) (string, error) {
	out, err := r.execSQL(ctx, container, pgTableCountsSQL)
	return strings.TrimSpace(out), err
}

func (r *MajorUpgradeRunner) execSQL(ctx context.Context, container, sql string) (string, error) {
	rc, err := r.Runtime.ExecWithInput(ctx, container, []string{"sh", "-c", `exec psql --no-password -v ON_ERROR_STOP=1 -Atq -U "$POSTGRES_USER" "$POSTGRES_USER"`}, strings.NewReader(sql))
	if err != nil {
		return "", err
	}
	defer func() { _ = rc.Close() }()
	b, err := io.ReadAll(rc)
	return string(b), err
}

func (r *MajorUpgradeRunner) waitSQL(ctx context.Context, container string) error {
	deadline := time.Now().Add(r.wait())
	for {
		_, err := r.execSQL(ctx, container, "SELECT 1;")
		if err == nil {
			return nil
		}
		if !time.Now().Before(deadline) {
			return err
		}
		if err := sleepCtx(ctx, r.poll()); err != nil {
			return err
		}
	}
}

func (r *MajorUpgradeRunner) copyVolume(ctx context.Context, src, dst string) error {
	return CopyVolume(ctx, r.Runtime, src, dst)
}

func (r *MajorUpgradeRunner) wipeVolume(ctx context.Context, name string) error {
	return WipeVolume(ctx, r.Runtime, name)
}

func (r *MajorUpgradeRunner) waitContainerGone(ctx context.Context, name string) error {
	deadline := time.Now().Add(r.wait())
	for {
		state, err := r.Runtime.InspectByName(ctx, name)
		if err != nil {
			return fmt.Errorf("inspect %q: %w", name, err)
		}
		if state == nil { // A container that only stopped can still be restarted by Docker.
			return nil
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("container %q was not stopped within %s", name, r.wait())
		}
		if err := sleepCtx(ctx, r.poll()); err != nil {
			return err
		}
	}
}

// waitContainerRunning waits for the reconciler to bring the container up on
// the expected version's image.
func (r *MajorUpgradeRunner) waitContainerRunning(ctx context.Context, run *upgradeRun, version string) error {
	name := run.container
	deadline := time.Now().Add(r.wait())
	for {
		state, err := r.Runtime.InspectByName(ctx, name)
		if err == nil && state != nil && state.Running && strings.HasSuffix(state.Image, ":"+database.ImageTag(run.engine, version)) {
			if database.IsMySQLFamily(run.engine) {
				var password string
				if err := r.retry(ctx, func() (err error) { password, err = r.password(ctx, run.engine, run.name); return err }); err != nil {
					return err
				}
				if err := r.waitMySQL(ctx, run.engine, name, password); err != nil {
					return err
				}
				return r.checkMySQLSeries(ctx, name, password, version)
			}
			return r.waitSQL(ctx, name)
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("container %q did not come up on version %s within %s", name, version, r.wait())
		}
		if err := sleepCtx(ctx, r.poll()); err != nil {
			return err
		}
	}
}

func (r *MajorUpgradeRunner) finish(id, status, msg string) error {
	return r.Store.FinishMajorUpgrade(context.Background(), id, status, msg, r.now().UTC().Format(time.RFC3339))
}

func (r *MajorUpgradeRunner) nudge() {
	if r.Nudge != nil {
		r.Nudge()
	}
}

func (r *MajorUpgradeRunner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *MajorUpgradeRunner) wait() time.Duration {
	if r.Wait > 0 {
		return r.Wait
	}
	return defaultUpgradeWait
}

func (r *MajorUpgradeRunner) poll() time.Duration {
	if r.Poll > 0 {
		return r.Poll
	}
	return defaultUpgradePoll
}

func (r *MajorUpgradeRunner) log() *slog.Logger {
	if r.Logger != nil {
		return r.Logger
	}
	return slog.Default()
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func majorLabel(version string) string {
	end := 0
	for end < len(version) && version[end] >= '0' && version[end] <= '9' {
		end++
	}
	return version[:end]
}

// shortID keeps the alphanumeric characters of an id for use in a volume name.
func shortID(id string) string {
	return strings.ToLower(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, id))
}
