package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// cloneWALDir holds the copied WAL inside the new data directory; relative
// because restore_command runs with the data directory as its cwd.
const cloneWALDir = "levelrail_pitr_wal"

const (
	cloneLocalWALMount  = "/pitr-local-wal"
	cloneRemoteWALMount = "/pitr-remote-wal"
)

// cloneVolumes is what the runtime must offer so a clone can refuse an existing
// target and remove its own partial volumes.
type cloneVolumes interface {
	VolumeExists(ctx context.Context, name string) (bool, error)
	RemoveVolume(ctx context.Context, name string) error
}

// cloneVolumeResolver tells the reconciler the pre-filled volume is intended.
type cloneVolumeResolver interface {
	SetDatabaseVolumeResolved(ctx context.Context, name string) error
}

type pitrClone struct {
	sourceName, newName, baseBackupID, sourceContainer, newContainer string
	target                                                           time.Time
}

// RunPITRCloneRestore restores sourceName at target into the new, suspended
// database newName. The source volumes are only ever mounted read only, and the
// attempt is recorded against the source. Expected to run detached.
func (r *PITRRunner) RunPITRCloneRestore(ctx context.Context, historyID, sourceName, newName, baseBackupHistoryID, sourceContainer, newContainer string, target time.Time) error {
	// ref: 10efba272b3a
	if sourceName == newName || sourceContainer == newContainer {
		return errors.New("backup: pitr clone: the new database must differ from the source")
	}
	ctx, release, lockErr := LockRestore(ctx, newContainer)
	if lockErr != nil {
		return lockErr
	}
	defer release()

	if err := r.Store.StartPITRRestoreHistory(ctx, store.PITRRestoreHistory{
		ID:                  historyID,
		DatabaseName:        sourceName,
		BaseBackupHistoryID: baseBackupHistoryID,
		TargetTimestamp:     target.UTC().Format(time.RFC3339),
		StartedAt:           r.now().UTC().Format(time.RFC3339),
		Error:               cloneNote(newName, clonePreparing),
	}); err != nil {
		return fmt.Errorf("backup: start pitr restore history %q: %w", historyID, err)
	}

	runErr := r.clone(ctx, historyID, pitrClone{sourceName, newName, baseBackupHistoryID, sourceContainer, newContainer, target})

	status, errMsg := store.BackupStatusSucceeded, cloneNote(newName, cloneDone)
	if runErr != nil {
		status, errMsg = store.BackupStatusFailed, runErr.Error()+cloneLeftover(newName)
	}
	if err := r.Store.FinishPITRRestoreHistory(context.WithoutCancel(ctx), historyID, status, errMsg, r.now().UTC().Format(time.RFC3339)); err != nil {
		return fmt.Errorf("backup: finish pitr restore history %q: %w", historyID, err)
	}
	return runErr
}

func (r *PITRRunner) clone(ctx context.Context, historyID string, c pitrClone) (retErr error) {
	vols, ok := r.Runtime.(cloneVolumes)
	resolver, rok := r.Store.(cloneVolumeResolver)
	journal, jok := r.Store.(cloneJournal)
	if !ok || !rok || !jok {
		return errors.New("this runtime or store cannot restore into a new database")
	}

	bh, err := r.Store.GetBaseBackupHistory(ctx, c.baseBackupID)
	if err != nil {
		return fmt.Errorf("get base backup history %q: %w", c.baseBackupID, err)
	}
	if bh.Status != store.BackupStatusSucceeded || bh.DatabaseName != c.sourceName {
		return fmt.Errorf("base backup %q is not a succeeded backup of %q", c.baseBackupID, c.sourceName)
	}
	settled, err := baseBackupSettledAt(bh)
	if err != nil {
		return err
	}
	if c.target.Before(settled) {
		return fmt.Errorf("target time %s is before base backup %q finished at %s", c.target.UTC().Format(time.RFC3339), bh.ID, settled.UTC().Format(time.RFC3339))
	}

	timeline, err := r.timelineFor(ctx, historyID, bh, c.target)
	if err != nil {
		return err
	}

	dataVolume := "db-" + c.newName + "-data"
	stagingVolume := "db-" + c.newName + "-pitr-staging"
	for _, name := range []string{dataVolume, stagingVolume} {
		exists, err := vols.VolumeExists(ctx, name)
		if err != nil {
			return fmt.Errorf("check volume %q: %w", name, err)
		}
		if exists {
			return fmt.Errorf("volume %q already exists: refusing to restore over it", name)
		}
	}
	state, err := r.Runtime.InspectByName(ctx, c.newContainer)
	if err != nil {
		return fmt.Errorf("inspect %q: %w", c.newContainer, err)
	}
	if state != nil {
		return fmt.Errorf("container %q already exists: refusing to restore over it", c.newContainer)
	}
	// Recorded before any volume exists: from here on, both volumes belong to this attempt.
	if err := journal.NotePITRRestoreHistory(ctx, historyID, cloneNote(c.newName, cloneFilling)); err != nil {
		return fmt.Errorf("record the clone attempt: %w", err)
	}
	if err := r.Store.UpdateDatabaseSuspended(ctx, c.newName, true); err != nil {
		return fmt.Errorf("suspend database %q: %w", c.newName, err)
	}

	dest, err := resolveTargetDestination(ctx, r.Store, r.Secrets, bh.TargetID)
	if err != nil {
		return err
	}
	tar, err := r.Downloader.Download(ctx, dest, bh.ObjectKey)
	if err != nil {
		return fmt.Errorf("download base backup %q object %q: %w", bh.ID, bh.ObjectKey, err)
	}
	defer func() { _ = tar.Close() }()

	// Only volumes this attempt created are listed here, so nothing else can be removed.
	var created []string
	defer func() {
		cleanupCtx := context.WithoutCancel(ctx)
		if retErr != nil {
			retErr = errors.Join(retErr, r.discardClone(cleanupCtx, vols, c, created))
			return
		}
		for _, name := range created {
			if name == stagingVolume {
				rmCtx, cancel := docker.DetachedContext(cleanupCtx)
				_ = vols.RemoveVolume(rmCtx, name)
				cancel()
			}
		}
	}()

	if r.WAL != nil {
		if err := r.Runtime.EnsureVolume(ctx, stagingVolume); err != nil {
			return fmt.Errorf("create volume %q: %w", stagingVolume, err)
		}
		created = append(created, stagingVolume)
		root, err := walRoot(ctx, r.Store, c.sourceName)
		if err != nil {
			return err
		}
		if _, err := r.WAL.Fetch(ctx, dest, root, stagingVolume, bh.LSN); err != nil {
			return fmt.Errorf("fetch shipped wal for %q: %w", c.sourceName, err)
		}
	}

	mounts := []docker.VolumeMount{{Name: dataVolume, ContainerPath: volumeMountPath}}
	if r.WAL != nil {
		mounts = append(mounts, docker.VolumeMount{Name: stagingVolume, ContainerPath: cloneRemoteWALMount, ReadOnly: true})
	}
	if r.WALVolume != nil {
		local := r.WALVolume(c.sourceName)
		// Mounting a missing volume would create it, which counts as writing to the source.
		exists, err := vols.VolumeExists(ctx, local)
		if err != nil {
			return fmt.Errorf("check volume %q: %w", local, err)
		}
		if exists {
			mounts = append(mounts, docker.VolumeMount{Name: local, ContainerPath: cloneLocalWALMount, ReadOnly: true})
		}
	}

	if err := r.Runtime.EnsureVolume(ctx, dataVolume); err != nil {
		return fmt.Errorf("create volume %q: %w", dataVolume, err)
	}
	created = append(created, dataVolume)
	if err := r.populateClone(ctx, mounts, tar, c.target, timeline); err != nil {
		return fmt.Errorf("fill data volume %q: %w", dataVolume, err)
	}

	if err := resolver.SetDatabaseVolumeResolved(ctx, c.newName); err != nil {
		return fmt.Errorf("mark volume of %q ready: %w", c.newName, err)
	}
	if err := r.Store.UpdateDatabaseSuspended(ctx, c.newName, false); err != nil {
		return fmt.Errorf("start database %q: %w", c.newName, err)
	}
	r.nudge()
	if err := r.waitContainerRunning(ctx, c.newContainer); err != nil {
		return err
	}
	if err := r.waitClonePromoted(ctx, c.newContainer, c.sourceName); err != nil {
		return err
	}
	if err := drainExec(ctx, r.Runtime, c.newContainer, []string{"sh", "-c", cloneAdoptScript, "sh", c.sourceName}); err != nil {
		return fmt.Errorf("rename the restored role and database to %q: %w", c.newName, err)
	}
	return nil
}

// discardClone leaves the new database stopped and removes what this attempt created.
func (r *PITRRunner) discardClone(ctx context.Context, vols cloneVolumes, c pitrClone, created []string) error {
	if len(created) == 0 {
		return nil
	}
	if err := r.Store.UpdateDatabaseSuspended(ctx, c.newName, true); err != nil {
		return fmt.Errorf("cleanup: suspend %q: %w", c.newName, err)
	}
	r.nudge()
	if err := r.waitContainerGone(ctx, c.newContainer); err != nil {
		return fmt.Errorf("cleanup: %w", err)
	}
	var errs []error
	for _, name := range created {
		rmCtx, cancel := docker.DetachedContext(ctx)
		err := vols.RemoveVolume(rmCtx, name)
		cancel()
		if err != nil {
			errs = append(errs, fmt.Errorf("cleanup: remove volume %q: %w", name, err))
		}
	}
	return errors.Join(errs...)
}

// cloneFillCmd extracts the base backup, then overlays shipped and local WAL
// (local last, it is the newest) into the new data directory.
var cloneFillCmd = []string{"sh", "-c", fmt.Sprintf(
	`set -e; tar -xf - -C %[1]s; rm -rf %[1]s/%[2]s; mkdir -p %[1]s/%[2]s; for d in %[3]s %[4]s; do if [ -d "$d" ]; then cp -a "$d"/. %[1]s/%[2]s/; fi; done; chown -R %[5]d:%[6]d %[1]s; chmod 700 %[1]s`,
	volumeMountPath, cloneWALDir, cloneRemoteWALMount, cloneLocalWALMount, postgresContainerUID, postgresContainerGID,
)}

func (r *PITRRunner) populateClone(ctx context.Context, mounts []docker.VolumeMount, tar io.Reader, target time.Time, timeline string) error {
	suffix, err := randomHelperSuffix()
	if err != nil {
		return fmt.Errorf("generate helper container name: %w", err)
	}
	id, err := r.Runtime.Create(ctx, docker.ContainerSpec{
		Name:    "pitrclone-" + suffix,
		Image:   volumeHelperImage,
		Command: []string{"sleep", "86400"},
		Volumes: mounts,
	})
	if err != nil {
		return fmt.Errorf("create helper container: %w", err)
	}
	defer func() { _ = docker.RemoveDetached(ctx, r.Runtime, id) }()
	if err := r.Runtime.Start(ctx, id); err != nil {
		return fmt.Errorf("start helper container: %w", err)
	}
	rc, err := r.Runtime.ExecWithInput(ctx, id, cloneFillCmd, completeTarTail(tar))
	if err != nil {
		return fmt.Errorf("extract base backup: %w", err)
	}
	_, err = io.Copy(io.Discard, rc)
	_ = rc.Close()
	if err != nil {
		return fmt.Errorf("extract base backup: %w", err)
	}
	// The clone never archives, so it cannot add to any WAL history.
	return writePITRRecoveryFiles(ctx, r.Runtime, id, pitrRecoveryConf(cloneWALDir, target, timeline)+"archive_mode = 'off'\n")
}

// cloneRecoveryCheck connects as the source's role: the new one does not exist yet.
const cloneRecoveryCheck = `exec psql --no-password -U "$1" -d template1 -Atq -c "SELECT pg_is_in_recovery()"`

func (r *PITRRunner) waitClonePromoted(ctx context.Context, containerName, sourceRole string) error {
	deadline := time.Now().Add(r.promoteTimeout())
	for {
		rc, err := r.Runtime.Exec(ctx, containerName, []string{"sh", "-c", cloneRecoveryCheck, "sh", sourceRole})
		if err == nil {
			out, readErr := io.ReadAll(rc)
			_ = rc.Close()
			if readErr == nil && strings.TrimSpace(string(out)) == "f" {
				return nil
			}
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("database in container %q did not finish recovery and promote within %s", containerName, r.promoteTimeout())
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(r.pollInterval()):
		}
	}
}

// cloneAdoptScript renames the copied owner role and database to the new
// database's own name and password, then drops the recovery leftovers.
const cloneAdoptScript = `set -e
src="$1"
q() { psql -v ON_ERROR_STOP=1 --no-password -Atq -d template1 "$@"; }
q -U "$src" -c "CREATE ROLE levelrail_pitr_adopt SUPERUSER LOGIN"
q -U levelrail_pitr_adopt -v src="$src" -v dst="$POSTGRES_USER" -v pw="$POSTGRES_PASSWORD" <<'SQL'
-- The source's logging settings came along; keep the new password out of the server log.
SET log_statement = 'none';
SET log_min_duration_statement = -1;
SET log_min_error_statement = 'panic';
SELECT set_config(name, CASE name WHEN 'log_min_duration_sample' THEN '-1' ELSE '0' END, false)
  FROM pg_settings WHERE name IN ('log_min_duration_sample', 'log_transaction_sample_rate');
ALTER ROLE :"src" RENAME TO :"dst";
ALTER ROLE :"dst" WITH PASSWORD :'pw';
ALTER DATABASE :"src" RENAME TO :"dst";
SQL
q -U "$POSTGRES_USER" -c "DROP ROLE levelrail_pitr_adopt"
rm -rf "$PGDATA/` + cloneWALDir + `"
: > "$PGDATA/` + pitrConfFile + `"
`
