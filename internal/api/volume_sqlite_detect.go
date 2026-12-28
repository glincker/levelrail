package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/volumefiles"
)

const sqliteScanTimeout = 60 * time.Second

type volumeSqliteResource struct {
	Files     []backup.SqliteFile `json:"files"`
	Truncated bool                `json:"truncated,omitempty"`
	// SqlitePath is what the backup schedule copies safely today, empty for a plain file copy.
	SqlitePath string `json:"sqlite_path,omitempty"`
	// Scheduled is false when there is no backup schedule to change.
	Scheduled bool `json:"scheduled"`
}

type applyVolumeSqliteRequest struct {
	Path string `json:"path"`
	// Preview reports the change without saving it.
	Preview bool `json:"preview,omitempty"`
}

type volumeSqliteApplyResource struct {
	Path     string `json:"path"`
	Previous string `json:"previous,omitempty"`
	Schedule string `json:"schedule"`
	Applied  bool   `json:"applied"`
}

// handleDetectVolumeSqlite handles GET /api/v1/apps/{name}/volumes/{volume}/sqlite.
func (rt *Router) handleDetectVolumeSqlite(w http.ResponseWriter, r *http.Request) {
	// ref: 2c2bb823862f
	node, dockerVolume, ok := rt.volumeFileTarget(w, r)
	if !ok {
		return
	}
	skip, err := rt.volumeProtectedPaths(r.Context(), dockerVolume)
	if err != nil {
		rt.internalError(w, "api: detect sqlite: protected path check failed", err, slog.String("name", r.PathValue("name")))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), sqliteScanTimeout)
	defer cancel()
	found, truncated, err := backup.DetectSqlite(ctx, node, dockerVolume, skip)
	if err != nil {
		rt.writeVolumeFileError(w, "api: detect sqlite failed", err, slog.String("name", r.PathValue("name")))
		return
	}
	out := volumeSqliteResource{Files: found, Truncated: truncated}
	if out.Files == nil {
		out.Files = []backup.SqliteFile{}
	}
	if rt.serviceVolumeBackupSchedule != nil {
		cfg, err := rt.serviceVolumeBackupSchedule.GetServiceVolumeBackupSchedule(r.Context(), r.PathValue("name"), r.PathValue("volume"))
		if err == nil {
			out.SqlitePath = cfg.SqlitePath
			out.Scheduled = cfg.BackupTargetID != "" && cfg.BackupSchedule != ""
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// handleApplyVolumeSqlite sets sqlite_path on the existing schedule, so the next
// backup is a consistent copy of that database.
func (rt *Router) handleApplyVolumeSqlite(w http.ResponseWriter, r *http.Request) {
	var req applyVolumeSqliteRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if err := backup.ValidateSqlitePath(req.Path); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	node, dockerVolume, ok := rt.volumeFileTarget(w, r)
	if !ok {
		return
	}
	name, vol := r.PathValue("name"), r.PathValue("volume")
	rel, err := volumefiles.Clean(req.Path)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}
	if !rt.guardVolumePath(w, r, node, dockerVolume, rel) {
		return
	}
	if rt.serviceVolumeBackupSchedule == nil {
		writeError(w, http.StatusNotImplemented, "volume backups are not configured on this control plane")
		return
	}
	cfg, err := rt.serviceVolumeBackupSchedule.GetServiceVolumeBackupSchedule(r.Context(), name, vol)
	if err != nil || cfg.BackupTargetID == "" || cfg.BackupSchedule == "" {
		writeError(w, http.StatusConflict, "set a backup schedule for this volume first")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), sqliteScanTimeout)
	defer cancel()
	isDB, err := backup.IsSqlite(ctx, node, dockerVolume, rel)
	if err != nil {
		rt.writeVolumeFileError(w, "api: apply sqlite path failed", err, slog.String("name", name))
		return
	}
	if !isDB {
		writeError(w, http.StatusBadRequest, "that file is not a SQLite database")
		return
	}
	out := volumeSqliteApplyResource{Path: rel, Previous: cfg.SqlitePath, Schedule: cfg.BackupSchedule}
	if !req.Preview {
		if err := rt.serviceVolumeBackupSchedule.SetServiceVolumeBackupSchedule(r.Context(), name, vol, cfg.BackupTargetID, cfg.BackupSchedule, cfg.BackupRetain, cfg.BackupRetainDays, rel); err != nil {
			rt.internalError(w, "api: apply sqlite path failed", err, slog.String("name", name), slog.String("volume", vol))
			return
		}
		out.Applied = true
	}
	writeJSON(w, http.StatusOK, out)
}
