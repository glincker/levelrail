package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// errWalkCapped stops the walk once the file cap is reached.
var errWalkCapped = errors.New("backup: volume walk reached its file cap")

// walkVolume counts regular files and their bytes under root, stopping after maxFiles.
func walkVolume(root string, maxFiles int) (files, bytes int64, capped bool, err error) {
	// ref: 892a6a7698c9
	err = filepath.WalkDir(root, func(_ string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if files >= int64(maxFiles) {
			return errWalkCapped
		}
		info, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		files++
		bytes += info.Size()
		return nil
	})
	if errors.Is(err, errWalkCapped) {
		return files, bytes, true, nil
	}
	return files, bytes, false, err
}

// recordVolumeVerification saves the report for one finished volume restore in the same
// store type databases use, with its own file and byte fields.
// A remote node or unwired mountpoint is reported as not inspected, never guessed.
func (r *RestoreRunner) recordVolumeVerification(ctx context.Context, historyID, serviceName, dockerVolumeName string, started time.Time, runErr error) {
	saver, ok := r.Store.(restoreVerificationSaver)
	if !ok {
		return
	}
	ctx = context.WithoutCancel(ctx)
	v := store.RestoreVerification{RestoreHistoryID: historyID, ChecksumState: store.RestoreChecksumUnchecked, TableCount: -1, RowEstimate: -1,
		Kind: store.RestoreKindVolume, FileCount: -1, TotalBytes: -1, NotInspected: true}
	switch {
	case runErr != nil:
		v.Verdict, v.Reason = store.RestoreVerdictFail, "restore failed: "+runErr.Error()
	default:
		v.Verdict, v.Reason = store.RestoreVerdictPass, r.inspectVolume(ctx, serviceName, dockerVolumeName, &v)
	}
	v.DurationMS = r.now().Sub(started).Milliseconds()
	v.CreatedAt = r.now().UTC().Format(time.RFC3339)
	_ = saver.SaveRestoreVerification(ctx, v)
}

const volumeNotInspected = "volume restored; contents not inspected"

func (r *RestoreRunner) inspectVolume(ctx context.Context, serviceName, dockerVolumeName string, v *store.RestoreVerification) string {
	if rt, err := r.Nodes.runtime(ctx, serviceName); err != nil || rt != nil || r.VolumeMountpoint == nil {
		return volumeNotInspected + " (not on this server)"
	}
	root, err := r.VolumeMountpoint(ctx, dockerVolumeName)
	if err != nil {
		return volumeNotInspected + " (path unavailable)"
	}
	maxFiles := defaultVolumeReportMaxFiles
	if r.VolumeReportMaxFiles != nil {
		if n := r.VolumeReportMaxFiles(ctx); n > 0 {
			maxFiles = n
		}
	}
	files, size, capped, err := walkVolume(root, maxFiles)
	if err != nil {
		v.Verdict = store.RestoreVerdictFail
		return "volume restored but its files could not be read"
	}
	v.FileCount, v.TotalBytes, v.NotInspected = files, size, false
	if capped {
		return fmt.Sprintf("volume restored; counted the first %d files, %d bytes", files, size)
	}
	return fmt.Sprintf("volume restored: %d files, %d bytes", files, size)
}
