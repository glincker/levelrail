package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

// RestoreVerificationStore is optional on the store, like the other late read surfaces.
type RestoreVerificationStore interface {
	GetRestoreVerification(ctx context.Context, databaseName, restoreID string) (store.RestoreVerification, error)
}

// restoreVerificationResource is the report of one restore run. TableCount and
// RowEstimate are -1 when the engine has no probe.
type restoreVerificationResource struct {
	RestoreID     string `json:"restore_id"`
	Verdict       string `json:"verdict"`
	Reason        string `json:"reason"`
	ChecksumState string `json:"checksum_state"`
	TableCount    int64  `json:"table_count"`
	RowEstimate   int64  `json:"row_estimate"`
	DurationMS    int64  `json:"duration_ms"`
	CreatedAt     string `json:"created_at"`
}

// handleGetRestoreVerification returns the verification report of one restore run, covering checksum state, table probe, duration and verdict. AbilityRead: it only reports what an earlier restore already recorded.
// Route: GET /api/v1/databases/{name}/restores/{restoreId}/verification.
func (rt *Router) handleGetRestoreVerification(w http.ResponseWriter, r *http.Request) {
	// ref: b77487981b90
	name := r.PathValue("name")
	restoreID := r.PathValue("restoreId")

	src, ok := rt.restoreHistory.(RestoreVerificationStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "restore verification is not available")
		return
	}
	v, err := src.GetRestoreVerification(r.Context(), name, restoreID)
	if errors.Is(err, store.ErrRestoreVerificationNotFound) {
		writeError(w, http.StatusNotFound, "no verification recorded for this restore")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get restore verification failed", err, slog.String("name", name), slog.String("restore_id", restoreID))
		return
	}
	writeJSON(w, http.StatusOK, restoreVerificationResource{
		RestoreID: v.RestoreHistoryID, Verdict: v.Verdict, Reason: v.Reason, ChecksumState: v.ChecksumState,
		TableCount: v.TableCount, RowEstimate: v.RowEstimate, DurationMS: v.DurationMS, CreatedAt: v.CreatedAt,
	})
}

// VolumeRestoreVerificationStore is optional on the store, like RestoreVerificationStore.
type VolumeRestoreVerificationStore interface {
	GetVolumeRestoreVerification(ctx context.Context, serviceName, volumeName, restoreID string) (store.RestoreVerification, error)
}

// volumeRestoreVerificationResource is the report of one volume restore run.
// FileCount and TotalBytes are -1 when not_inspected is true.
type volumeRestoreVerificationResource struct {
	RestoreID     string `json:"restore_id"`
	Kind          string `json:"kind"`
	Verdict       string `json:"verdict"`
	Reason        string `json:"reason"`
	ChecksumState string `json:"checksum_state"`
	FileCount     int64  `json:"file_count"`
	TotalBytes    int64  `json:"total_bytes"`
	NotInspected  bool   `json:"not_inspected"`
	DurationMS    int64  `json:"duration_ms"`
	CreatedAt     string `json:"created_at"`
}

// handleGetVolumeRestoreVerification returns the report of one volume restore run: verdict, file count and bytes, or not inspected. AbilityRead: it only reports what an earlier restore already recorded.
// Route: GET /api/v1/apps/{name}/volumes/{volume}/restores/{restoreId}/verification.
func (rt *Router) handleGetVolumeRestoreVerification(w http.ResponseWriter, r *http.Request) {
	serviceName := r.PathValue("name")
	volumeName := r.PathValue("volume")
	restoreID := r.PathValue("restoreId")

	src, ok := rt.restoreHistory.(VolumeRestoreVerificationStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "restore verification is not available")
		return
	}
	if _, ok := rt.loadServiceVolume(w, r, serviceName, volumeName, "api: get volume restore verification: load service failed"); !ok {
		return
	}
	v, err := src.GetVolumeRestoreVerification(r.Context(), serviceName, volumeName, restoreID)
	if errors.Is(err, store.ErrRestoreVerificationNotFound) {
		writeError(w, http.StatusNotFound, "no verification recorded for this restore")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get volume restore verification failed", err, slog.String("service", serviceName), slog.String("volume", volumeName), slog.String("restore_id", restoreID))
		return
	}
	writeJSON(w, http.StatusOK, volumeRestoreVerificationResource{
		RestoreID: v.RestoreHistoryID, Kind: v.Kind, Verdict: v.Verdict, Reason: v.Reason, ChecksumState: v.ChecksumState,
		FileCount: v.FileCount, TotalBytes: v.TotalBytes, NotInspected: v.NotInspected, DurationMS: v.DurationMS, CreatedAt: v.CreatedAt,
	})
}

// RestoreReverifier is optional on the restore runner: it re-runs the probe of a finished restore.
type RestoreReverifier interface {
	StartReverify(ctx context.Context, historyID, engine, containerName, backupID string) error
}

type restoreVerifyAccepted struct {
	RestoreID string `json:"restore_id"`
}

// handleVerifyRestore re-runs the verification of a finished database restore and replaces its report.
// Route: POST /api/v1/databases/{name}/restores/{restoreId}/verify.
func (rt *Router) handleVerifyRestore(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	restoreID := r.PathValue("restoreId")
	rv, ok := rt.restoreRunner.(RestoreReverifier)
	if !ok {
		writeError(w, http.StatusNotImplemented, "restore verification is not available")
		return
	}
	db, ok := rt.loadDatabaseForRunner(w, r, name, "api: verify restore: load database failed")
	if !ok {
		return
	}
	history, err := rt.restoreHistory.ListRestoreHistory(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: verify restore: list history failed", err, slog.String("name", name))
		return
	}
	var found *store.RestoreHistory
	for i := range history {
		if history[i].ID == restoreID {
			found = &history[i]
			break
		}
	}
	if found == nil {
		writeError(w, http.StatusNotFound, "restore not found")
		return
	}
	if found.ResourceKind != "" && found.ResourceKind != store.BackupResourceKindDatabase {
		writeError(w, http.StatusConflict, "only a database restore can be verified")
		return
	}
	if found.Status != store.BackupStatusSucceeded {
		writeError(w, http.StatusConflict, fmt.Sprintf("restore has status %q, only a succeeded restore can be verified", found.Status))
		return
	}
	err = rv.StartReverify(r.Context(), restoreID, db.Engine, databaseContainerName(name), found.BackupHistoryID)
	if errors.Is(err, backup.ErrReverifyBusy) {
		writeError(w, http.StatusConflict, "a verification of this restore is already running")
		return
	}
	if err != nil {
		rt.internalError(w, "api: verify restore failed", err, slog.String("name", name), slog.String("restore_id", restoreID))
		return
	}
	writeJSON(w, http.StatusAccepted, restoreVerifyAccepted{RestoreID: restoreID})
}
