package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/volumefiles"
)

const (
	msgVolumeCompareTimeout = "comparing the files took too long, raise backups.browse_timeout for large volumes"
	msgVolumeUnchecked      = "the node holding this volume cannot check it, upgrade its agent and try again"
	msgVolumeTooManyFiles   = "this volume or backup has more files than the comparison limit, raise backup.volume_report_max_files"
)

// backupExcludesStore is the optional history surface that knows what a backup left out.
type backupExcludesStore interface {
	GetBackupExcludes(ctx context.Context, id string) ([]string, error)
}

// backupExcludedPaths lists what a backup was told to leave out, none for a full one.
func (rt *Router) backupExcludedPaths(ctx context.Context, backupID string) ([]string, error) {
	// ref: c5eb9d3b11bf
	es, ok := rt.backupHistory.(backupExcludesStore)
	if !ok {
		return nil, nil
	}
	return es.GetBackupExcludes(ctx, backupID)
}

type volumeRestorePreviewResource struct {
	BackupID string `json:"backup_id"`
	TakenAt  string `json:"taken_at"`
	// ExcludedPaths are the paths the backup was told to leave out.
	ExcludedPaths []string `json:"excluded_paths"`
	backup.VolumeRestorePreview
}

// startVolumeCompare takes a browse slot and a time limit: a comparison walks the whole volume.
func (rt *Router) startVolumeCompare(w http.ResponseWriter, r *http.Request) (ctx context.Context, done func(), ok bool) {
	if !acquireBackupBrowse(rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyBackupBrowseMaxConcurrent)) {
		writeError(w, http.StatusTooManyRequests, "too many backup folder listings are running, try again shortly")
		return nil, nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyBackupBrowseTimeout))
	return ctx, func() { cancel(); backupBrowsing.Add(-1) }, true
}

func (rt *Router) writeVolumeCompareError(ctx context.Context, w http.ResponseWriter, msg string, err error, attrs ...slog.Attr) {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		writeError(w, http.StatusGatewayTimeout, msgVolumeCompareTimeout)
	case errors.Is(err, backup.ErrTooManyFiles):
		writeError(w, http.StatusRequestEntityTooLarge, msgVolumeTooManyFiles)
	case errors.Is(err, backup.ErrVolumeUnchecked):
		writeError(w, http.StatusNotImplemented, msgVolumeUnchecked)
	case errors.Is(err, backup.ErrNotVolumeArchive):
		writeError(w, http.StatusConflict, "this backup is not a file archive, so its files cannot be compared")
	default:
		rt.internalError(w, msg, err, attrs...)
	}
}

// handleVolumeRestorePreview handles GET /api/v1/apps/{name}/volumes/{volume}/backups/{historyId}/restore-preview:
// what a full restore of that backup would add, overwrite and delete right now. It changes nothing.
func (rt *Router) handleVolumeRestorePreview(w http.ResponseWriter, r *http.Request) {
	if rt.backupDownloader == nil || rt.backupHistory == nil {
		writeError(w, http.StatusNotImplemented, "backups are not configured on this control plane (no master key set)")
		return
	}
	name, vol, historyID := r.PathValue("name"), r.PathValue("volume"), r.PathValue("historyId")
	nodeRuntime, dockerVolume, ok := rt.volumeRuntime(w, r)
	if !ok {
		return
	}
	h, ok := rt.loadVolumeBackupHistory(w, r, name, vol, historyID, "api: volume restore preview: load backup failed")
	if !ok {
		return
	}
	if h.Status != store.BackupStatusSucceeded {
		writeError(w, http.StatusConflict, "only a succeeded backup can be compared")
		return
	}
	paths, err := rt.backupExcludedPaths(r.Context(), historyID)
	if err != nil {
		rt.internalError(w, "api: volume restore preview: load excluded paths failed", err, slog.String("backup_id", historyID))
		return
	}
	excluded := nonNilStrings(paths)
	ctx, done, ok := rt.startVolumeCompare(w, r)
	if !ok {
		return
	}
	defer done()
	const failed = "api: volume restore preview failed"
	attr := slog.String("backup_id", historyID)
	maxFiles := rt.runtimeSettings.Int(ctx, runtimesettings.KeyBackupVolumeReportMaxFiles)
	live, err := backup.ListVolume(ctx, nodeRuntime, dockerVolume, maxFiles)
	if err != nil {
		rt.writeVolumeCompareError(ctx, w, failed, err, attr)
		return
	}
	stream, err := rt.backupDownloader.Download(ctx, historyID)
	if err != nil {
		rt.writeVolumeCompareError(ctx, w, failed, err, attr)
		return
	}
	defer func() { _ = stream.Close() }()
	preview, err := backup.PreviewVolumeRestore(live, ctxReader{ctx, stream}, excluded, maxFiles, volumefiles.EffectiveLimit(0))
	if err != nil {
		rt.writeVolumeCompareError(ctx, w, failed, err, attr)
		return
	}
	writeJSON(w, http.StatusOK, volumeRestorePreviewResource{
		BackupID: h.ID, TakenAt: h.StartedAt, ExcludedPaths: excluded, VolumeRestorePreview: preview,
	})
}

// handleVolumeExcludeCheck handles GET /api/v1/apps/{name}/volumes/{volume}/backup-policy/exclude-check?path=&path=:
// how much of the live volume those paths cover. It saves nothing.
func (rt *Router) handleVolumeExcludeCheck(w http.ResponseWriter, r *http.Request) {
	paths, err := backup.NormalizeExcludes(r.URL.Query()["path"])
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	nodeRuntime, dockerVolume, ok := rt.volumeRuntime(w, r)
	if !ok {
		return
	}
	ctx, done, ok := rt.startVolumeCompare(w, r)
	if !ok {
		return
	}
	defer done()
	live, err := backup.ListVolume(ctx, nodeRuntime, dockerVolume, rt.runtimeSettings.Int(ctx, runtimesettings.KeyBackupVolumeReportMaxFiles))
	if err != nil {
		rt.writeVolumeCompareError(ctx, w, "api: volume exclude check failed", err, slog.String("name", r.PathValue("name")))
		return
	}
	writeJSON(w, http.StatusOK, backup.CheckExcludes(live, paths))
}
