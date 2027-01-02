package dbupgrade

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

// BackupRunner takes a logical backup; *backup.Runner satisfies it.
type BackupRunner interface {
	RunBackup(ctx context.Context, historyID, databaseName, engine, containerName, targetID string) error
}

// VerifyRunner checks a finished backup.
type VerifyRunner interface {
	VerifyBackup(ctx context.Context, verificationID, backupHistoryID, engine, checkedBy string) error
}

// RestoreRunner restores a logical backup into a running database.
type RestoreRunner interface {
	RunRestore(ctx context.Context, historyID, databaseName, backupHistoryID, engine, containerName string) error
}

// DockerStore is the store surface DockerRuntime reads and writes.
type DockerStore interface {
	GetDesiredDatabase(ctx context.Context, name string) (*store.DesiredDatabase, error)
	SaveDesiredDatabase(ctx context.Context, d store.DesiredDatabase) error
	UpdateDatabaseSuspended(ctx context.Context, name string, suspended bool) error
	GetBackupHistory(ctx context.Context, id string) (store.BackupHistory, error)
	ListBackupVerifications(ctx context.Context, backupHistoryID string, limit int) ([]store.BackupVerification, error)
	ListRunningMajorUpgrades(ctx context.Context) ([]store.MajorUpgrade, error)
	ListRestoreHistory(ctx context.Context, databaseName string) ([]store.RestoreHistory, error)
}

// VolumeRuntime is docker.Runtime plus volume management.
type VolumeRuntime interface {
	docker.Runtime
	EnsureVolume(ctx context.Context, name string) error
	RemoveVolume(ctx context.Context, name string) error
}

// DockerRuntime implements Runtime against the Docker daemon of the server each database
// runs on and the existing backup, verification and restore runners.
type DockerRuntime struct {
	Store  DockerStore
	Docker VolumeRuntime
	// Server returns the runtime of a node and whether it is another server. It fails when that
	// server is not connected. nil means every database runs on Docker.
	Server   func(nodeID string) (rt VolumeRuntime, remote bool, err error)
	Backups  BackupRunner
	Verifier VerifyRunner
	Restorer RestoreRunner
	// CopyVolume and WipeVolume are internal/backup's volume helpers.
	CopyVolume func(ctx context.Context, rt docker.Runtime, src, dst string) error
	WipeVolume func(ctx context.Context, rt docker.Runtime, name string) error
	// VolumeHasFiles guards every wipe: an empty copy is never put over real data.
	VolumeHasFiles func(ctx context.Context, rt docker.Runtime, name string) (bool, error)
	Nudge          func()
	// StopWait bounds the wait for the reconciler to stop a database.
	StopWait time.Duration
}

// ErrSnapshotEmpty means a snapshot holds nothing to restore, so trying again cannot help.
var ErrSnapshotEmpty = errors.New("the snapshot volume is missing or empty")

const verifiedBy = "database upgrade"

func dataVolume(name string) string { return "db-" + name + "-data" }

// server returns the runtime of nodeID, or ErrServerLost when it is not connected.
func (d *DockerRuntime) server(nodeID string) (VolumeRuntime, bool, error) {
	if d.Server == nil {
		return d.Docker, false, nil
	}
	rt, remote, err := d.Server(nodeID)
	if err != nil {
		return nil, true, fmt.Errorf("%w: %w", ErrServerLost, err)
	}
	return rt, remote, nil
}

// onServer runs do against the server the database is on. A failure counts as ErrServerLost when
// the session it used ended or the server stopped answering, whatever do reported.
func (d *DockerRuntime) onServer(ctx context.Context, name string, do func(rt VolumeRuntime) error) error {
	db, err := d.Store.GetDesiredDatabase(ctx, name)
	if err != nil {
		return fmt.Errorf("load database: %w", err)
	}
	used, remote, err := d.server(db.NodeID)
	if err != nil {
		return err
	}
	err = do(used)
	if err == nil || !remote || ctx.Err() != nil {
		return err
	}
	now, _, serr := d.server(db.NodeID)
	if serr != nil {
		return fmt.Errorf("%w (%w)", serr, err)
	}
	if now != used {
		return fmt.Errorf("%w: it reconnected during this step: %w", ErrServerLost, err)
	}
	if _, perr := now.InspectByName(ctx, database.ContainerName(name)); perr != nil {
		return fmt.Errorf("%w: %w (%w)", ErrServerLost, perr, err)
	}
	return err
}

// Reachable asks the database's server for its container. A deleted database counts as
// reachable, so the runner looks again and ends the run.
func (d *DockerRuntime) Reachable(ctx context.Context, name string) error {
	err := d.onServer(ctx, name, func(rt VolumeRuntime) error {
		_, err := rt.InspectByName(ctx, database.ContainerName(name))
		return err
	})
	if errors.Is(err, store.ErrDatabaseNotFound) {
		return nil
	}
	return err
}

// helperRuntime gives every helper container of one database the same name and removes a leftover
// first. A copy cut off by a lost session can still be writing on that server.
type helperRuntime struct {
	docker.Runtime
	name string
}

func helperName(name string) string { return "dbupgrade-helper-" + name }

func helpers(rt docker.Runtime, name string) helperRuntime {
	return helperRuntime{Runtime: rt, name: helperName(name)}
}

// Create implements docker.Runtime.
func (h helperRuntime) Create(ctx context.Context, spec docker.ContainerSpec) (string, error) {
	if err := h.clear(ctx); err != nil {
		return "", err
	}
	spec.Name = h.name
	return h.Runtime.Create(ctx, spec)
}

func (h helperRuntime) clear(ctx context.Context) error {
	st, err := h.InspectByName(ctx, h.name)
	if err != nil {
		return fmt.Errorf("look for a leftover upgrade helper: %w", err)
	}
	if st == nil {
		return nil
	}
	if err := h.Remove(ctx, st.ID, true); err != nil {
		return fmt.Errorf("remove the leftover upgrade helper: %w", err)
	}
	return nil
}

// Busy reports a running major upgrade or restore of the same database.
func (d *DockerRuntime) Busy(ctx context.Context, name string) (string, error) {
	majors, err := d.Store.ListRunningMajorUpgrades(ctx)
	if err != nil {
		return "", fmt.Errorf("list major upgrades: %w", err)
	}
	for _, u := range majors {
		if u.DatabaseName == name {
			return "a major upgrade of this database is running", nil
		}
	}
	restores, err := d.Store.ListRestoreHistory(ctx, name)
	if err != nil {
		return "", fmt.Errorf("list restores: %w", err)
	}
	for _, r := range restores {
		if r.Status == store.BackupStatusRunning {
			return "a restore of this database is running", nil
		}
	}
	return "", nil
}

// RunBackup takes a logical backup to the database's own backup target.
func (d *DockerRuntime) RunBackup(ctx context.Context, backupID string, db store.DesiredDatabase) error {
	if d.Backups == nil {
		return errors.New("backups are not configured on this control plane (no master key set)")
	}
	endRun, free := backup.TryClaimBackup(db.Name)
	if !free {
		return errors.New("a restore or import is running on this database, upgrade it when that finishes")
	}
	defer endRun()
	return d.onServer(ctx, db.Name, func(VolumeRuntime) error {
		return d.Backups.RunBackup(ctx, backupID, db.Name, db.Engine, database.ContainerName(db.Name), db.BackupTargetID)
	})
}

// BackupStatus returns "" when the backup row does not exist.
func (d *DockerRuntime) BackupStatus(ctx context.Context, backupID string) (string, error) {
	h, err := d.Store.GetBackupHistory(ctx, backupID)
	if errors.Is(err, store.ErrBackupHistoryNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return h.Status, nil
}

// RunVerify re-downloads the backup and checks its checksum and format.
func (d *DockerRuntime) RunVerify(ctx context.Context, verificationID, backupID, engine string) error {
	if d.Verifier == nil {
		return errors.New("backup verification is not configured on this control plane")
	}
	return d.Verifier.VerifyBackup(ctx, verificationID, backupID, engine, verifiedBy)
}

// VerifyStatus returns "" when the verification row does not exist.
func (d *DockerRuntime) VerifyStatus(ctx context.Context, backupID, verificationID string) (string, error) {
	list, err := d.Store.ListBackupVerifications(ctx, backupID, 50)
	if err != nil {
		return "", err
	}
	for _, v := range list {
		if v.ID == verificationID {
			return v.Status, nil
		}
	}
	return "", nil
}

// CheckImage pulls the target image by creating and removing a throwaway
// container, so a missing tag fails before the database stops.
func (d *DockerRuntime) CheckImage(ctx context.Context, name, engine, version string) error {
	ref := database.ImageRef(engine, version)
	return d.onServer(ctx, name, func(rt VolumeRuntime) error {
		id, err := helpers(rt, name).Create(ctx, docker.ContainerSpec{Image: ref, Command: []string{"true"}})
		if err != nil {
			return fmt.Errorf("image %s: %w", ref, err)
		}
		return rt.Remove(ctx, id, true)
	})
}

// ImageDigest returns the image ID the database container runs now.
func (d *DockerRuntime) ImageDigest(ctx context.Context, name string) (string, error) {
	digest := ""
	err := d.onServer(ctx, name, func(rt VolumeRuntime) error {
		st, err := rt.InspectByName(ctx, database.ContainerName(name))
		if err != nil {
			return err
		}
		if st == nil {
			return errors.New("the database container does not exist")
		}
		digest = st.ImageID
		return nil
	})
	return digest, err
}

// SnapshotData stops the database and copies its data volume into volume.
func (d *DockerRuntime) SnapshotData(ctx context.Context, name, volume string) error {
	return d.onServer(ctx, name, func(rt VolumeRuntime) error {
		if err := d.stop(ctx, rt, name); err != nil {
			return err
		}
		if err := rt.EnsureVolume(ctx, volume); err != nil {
			return fmt.Errorf("create snapshot volume: %w", err)
		}
		h := helpers(rt, name)
		if err := d.WipeVolume(ctx, h, volume); err != nil {
			return err
		}
		if err := d.CopyVolume(ctx, h, dataVolume(name), volume); err != nil {
			return err
		}
		return d.requireFiles(ctx, h, volume)
	})
}

// requireFiles refuses a missing or empty volume. Mounting a missing volume creates an empty one,
// which would otherwise look like a good copy.
func (d *DockerRuntime) requireFiles(ctx context.Context, rt docker.Runtime, volume string) error {
	ok, err := d.VolumeHasFiles(ctx, rt, volume)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: %s", ErrSnapshotEmpty, volume)
	}
	return nil
}

// SetVersion is the set-version path: save the version, then let the
// reconciler recreate the container on the same data volume.
func (d *DockerRuntime) SetVersion(ctx context.Context, name, version string) error {
	db, err := d.Store.GetDesiredDatabase(ctx, name)
	if err != nil {
		return fmt.Errorf("load database: %w", err)
	}
	if db.Version != version {
		next := *db
		next.Version = version
		if err := d.Store.SaveDesiredDatabase(ctx, next); err != nil {
			return fmt.Errorf("save version %s: %w", version, err)
		}
	}
	return d.Resume(ctx, name)
}

// Resume clears the suspended flag so the reconciler starts the database.
func (d *DockerRuntime) Resume(ctx context.Context, name string) error {
	if err := d.Store.UpdateDatabaseSuspended(ctx, name, false); err != nil {
		return fmt.Errorf("resume database: %w", err)
	}
	d.nudge()
	return nil
}

// Health checks the container runs version's image, then the engine check.
func (d *DockerRuntime) Health(ctx context.Context, db store.DesiredDatabase, version string, deep bool) (bool, string, error) {
	ready, reported := false, ""
	err := d.onServer(ctx, db.Name, func(rt VolumeRuntime) error {
		var err error
		ready, reported, err = health(ctx, rt, db, version, deep)
		return err
	})
	return ready, reported, err
}

func health(ctx context.Context, rt docker.Runtime, db store.DesiredDatabase, version string, deep bool) (bool, string, error) {
	st, err := rt.InspectByName(ctx, database.ContainerName(db.Name))
	if err != nil {
		return false, "", err
	}
	if st == nil || !st.Running || !strings.HasSuffix(st.Image, ":"+database.ImageTag(db.Engine, version)) {
		return false, "", nil
	}
	if !deep {
		return true, "", nil
	}
	cmd, err := HealthCommand(db.Engine)
	if err != nil {
		return false, "", err
	}
	rc, err := rt.Exec(ctx, database.ContainerName(db.Name), cmd)
	if err != nil {
		return false, "", err
	}
	defer func() { _ = rc.Close() }()
	out, err := io.ReadAll(rc)
	if err != nil {
		return false, "", fmt.Errorf("health check: %w", err)
	}
	return true, parseHealthVersion(string(out)), nil
}

// RestoreSnapshot puts the snapshot back as the data volume on version. The snapshot
// is checked before anything is wiped, and stays until the old version is healthy.
func (d *DockerRuntime) RestoreSnapshot(ctx context.Context, name, volume, version string) error {
	err := d.onServer(ctx, name, func(rt VolumeRuntime) error {
		h := helpers(rt, name)
		if err := d.requireFiles(ctx, h, volume); err != nil {
			return err
		}
		if err := d.stop(ctx, rt, name); err != nil {
			return err
		}
		if err := d.WipeVolume(ctx, h, dataVolume(name)); err != nil {
			return err
		}
		return d.CopyVolume(ctx, h, volume, dataVolume(name))
	})
	if err != nil {
		return err
	}
	return d.SetVersion(ctx, name, version)
}

// ResetData empties the data volume and starts version on it fresh.
func (d *DockerRuntime) ResetData(ctx context.Context, name, version string) error {
	err := d.onServer(ctx, name, func(rt VolumeRuntime) error {
		if err := d.stop(ctx, rt, name); err != nil {
			return err
		}
		return d.WipeVolume(ctx, helpers(rt, name), dataVolume(name))
	})
	if err != nil {
		return err
	}
	return d.SetVersion(ctx, name, version)
}

// RestoreBackup restores the verified pre-upgrade backup.
func (d *DockerRuntime) RestoreBackup(ctx context.Context, restoreID, backupID string, db store.DesiredDatabase) error {
	if d.Restorer == nil {
		return errors.New("restores are not configured on this control plane")
	}
	return d.onServer(ctx, db.Name, func(VolumeRuntime) error {
		return d.Restorer.RunRestore(ctx, restoreID, db.Name, backupID, db.Engine, database.ContainerName(db.Name))
	})
}

// RemoveVolume deletes a snapshot volume, after any leftover helper that still mounts it.
func (d *DockerRuntime) RemoveVolume(ctx context.Context, name, volume string) error {
	err := d.onServer(ctx, name, func(rt VolumeRuntime) error {
		if err := helpers(rt, name).clear(ctx); err != nil {
			return err
		}
		return rt.RemoveVolume(ctx, volume)
	})
	if errors.Is(err, store.ErrDatabaseNotFound) {
		return d.Docker.RemoveVolume(ctx, volume)
	}
	return err
}

// stop suspends the database and waits for the reconciler to remove it.
func (d *DockerRuntime) stop(ctx context.Context, rt docker.Runtime, name string) error {
	if err := d.Store.UpdateDatabaseSuspended(ctx, name, true); err != nil {
		return fmt.Errorf("suspend database: %w", err)
	}
	d.nudge()
	wait := d.StopWait
	if wait <= 0 {
		wait = DefaultHealthTimeout
	}
	deadline := time.Now().Add(wait)
	for {
		gone, err := backup.ContainerGone(ctx, rt, database.ContainerName(name))
		if err != nil {
			return fmt.Errorf("wait for the database container to go: %w", err)
		}
		if gone { // A container that only stopped can still be restarted by Docker.
			return nil
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("the database was not stopped within %s", wait)
		}
		if err := sleepCtx(ctx, time.Second); err != nil {
			return err
		}
	}
}

func (d *DockerRuntime) nudge() {
	if d.Nudge != nil {
		d.Nudge()
	}
}
