package backup

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// ObjectKeyRecorder rewrites a history row's key once the snapshot ID is known.
type ObjectKeyRecorder interface {
	SetBackupObjectKey(ctx context.Context, id, objectKey string) error
}

// incrementalTarget reports whether this volume backup goes to a restic repository.
// Sqlite snapshots, unsupported destinations and a local directory seen from another node keep the tar path.
func (r *Runner) incrementalTarget(ctx context.Context, targetID, sqlitePath string) (bool, error) {
	// ref: 8fe3d4d8dcc7
	if r.Restic == nil || sqlitePath != "" {
		return false, nil
	}
	t, err := r.Store.GetBackupTarget(ctx, targetID)
	if err != nil {
		return false, fmt.Errorf("get backup target %q: %w", targetID, err)
	}
	if !t.IncrementalVolumes || !ResticSupports(t.Endpoint) {
		return false, nil
	}
	return r.nodeRuntime == nil || !strings.HasPrefix(t.Endpoint, store.LocalEndpointScheme), nil
}

func (r *Runner) runResticVolume(ctx context.Context, historyID, serviceName, volumeName, dockerVolumeName, targetID string, excludes []string) (size int64, warning string, empty bool, err error) {
	rec, ok := r.Store.(ObjectKeyRecorder)
	if !ok {
		return 0, "", false, errors.New("history store cannot record a snapshot, so this backup could not be restored")
	}
	src := ResticSource{Service: serviceName, Volume: volumeName, DockerVolume: dockerVolumeName}
	if opts := r.Volume; opts != nil {
		src.MaxBytes = opts.MaxBytes
		if opts.Timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, opts.Timeout)
			defer cancel()
		}
	}
	policy, err := r.volumePolicy(ctx, serviceName, volumeName)
	if err != nil {
		return 0, "", false, err
	}
	if r.ArchiveExcludes != nil && !IsExternalOwner(serviceName) {
		if src.Excludes, err = r.ArchiveExcludes(ctx, serviceName, volumeName); err != nil {
			return 0, "", false, fmt.Errorf("backup: resolve protected files of %q: %w", volumeName, err)
		}
	}
	src.Excludes = append(src.Excludes, resticExcludes(excludes)...)
	dest, err := r.ResolveDestination(ctx, targetID)
	if err != nil {
		return 0, "", false, err
	}
	// Checked before quiescing, so a refused backup never pauses the app.
	if err := r.Restic.keyMayReach(ctx, r.nodeRuntime, targetID); err != nil {
		return 0, "", false, err
	}
	if r.Volume != nil && r.Volume.Quiesce != nil && (policy.PreHook != "" || policy.PostHook != "" || policy.Quiesce != "") {
		end, qerr := r.Volume.Quiesce.Begin(ctx, serviceName, policy)
		if qerr != nil {
			return 0, "", false, fmt.Errorf("prepare volume for backup: %w", qerr)
		}
		defer func() {
			if eerr := end(context.WithoutCancel(ctx)); eerr != nil {
				err = errors.Join(err, &recoveryError{fmt.Errorf("release volume after backup: %w", eerr)})
			}
		}()
	}
	snap, err := r.Restic.Backup(ctx, r.nodeRuntime, dest, src)
	if err != nil {
		return 0, "", false, fmt.Errorf("incremental backup of volume %q: %w", dockerVolumeName, err)
	}
	if err := rec.SetBackupObjectKey(context.WithoutCancel(ctx), historyID, ResticKey(serviceName, volumeName, snap.SnapshotID)); err != nil {
		return snap.Bytes, "", false, fmt.Errorf("record snapshot: %w", err)
	}
	return snap.Bytes, "", snap.Empty, nil
}
