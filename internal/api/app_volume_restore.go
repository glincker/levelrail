package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/store"
)

// ServiceVolumeRestoreHistoryStore is the store surface the volume
// restore history handler needs, the volume counterpart of
// RestoreHistoryStore (restore.go).
type ServiceVolumeRestoreHistoryStore interface {
	ListServiceVolumeRestoreHistory(ctx context.Context, serviceName, volumeName string) ([]store.RestoreHistory, error)
}

// ServiceVolumeRestoreRunner is the volume counterpart of RestoreRunner; *backup.RestoreRunner satisfies it structurally.
type ServiceVolumeRestoreRunner interface {
	RunVolumeRestore(ctx context.Context, historyID, serviceName, volumeName, dockerVolumeName, backupHistoryID string) error
}

type triggerVolumeRestoreRequest struct {
	BackupID string `json:"backup_id"`
	// AcceptExcluded confirms losing the live files in paths the backup left out.
	AcceptExcluded bool `json:"accept_excluded,omitempty"`
}

const codeBackupExcludedPaths = "backup_excluded_paths"

// volumeRestoreRefusal names the paths a restore would delete and not bring back.
type volumeRestoreRefusal struct {
	Error         string   `json:"error"`
	Code          string   `json:"code"`
	ExcludedPaths []string `json:"excluded_paths"`
}

// handleTriggerVolumeRestore is AbilityRoot: a volume restore irreversibly overwrites all of the volume's contents.
func (rt *Router) handleTriggerVolumeRestore(w http.ResponseWriter, r *http.Request) {
	if rt.refuseIfProtectedEnvironment(w, r, r.PathValue("name"), hintVolumeDataProtected) || rt.refuseIfProtected(w, r, r.PathValue("name")) {
		return
	}
	if rt.serviceVolumeRestoreRunner == nil {
		writeError(w, http.StatusNotImplemented, "restores are not configured on this control plane (no master key set)")
		return
	}

	serviceName := r.PathValue("name")
	volumeName := r.PathValue("volume")

	dockerVolumeName, ok := rt.loadServiceVolume(w, r, serviceName, volumeName, "api: trigger volume restore: load service failed")
	if !ok {
		return
	}

	var req triggerVolumeRestoreRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.BackupID == "" {
		writeError(w, http.StatusBadRequest, "backup_id is required")
		return
	}

	hist, err := rt.backupHistory.GetBackupHistory(r.Context(), req.BackupID)
	if errors.Is(err, store.ErrBackupHistoryNotFound) {
		writeError(w, http.StatusNotFound, "backup not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: trigger volume restore: load backup history failed", err, slog.String("backup_id", req.BackupID))
		return
	}
	if hist.ServiceName != serviceName || hist.VolumeName != volumeName {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("backup %q was not taken from %s/%s", req.BackupID, serviceName, volumeName))
		return
	}
	if rt.refuseForeignVolumeBackup(w, r, serviceName, hist) {
		return
	}
	if hist.Status != store.BackupStatusSucceeded {
		writeError(w, http.StatusConflict, fmt.Sprintf("backup %q has status %q, only a succeeded backup can be restored from", req.BackupID, hist.Status))
		return
	}
	if err := backup.RefuseEmptyBackup(hist); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}

	if err := backup.CheckNoImport(serviceName); err != nil {
		writeImportBusy(w)
		return
	}
	if rt.refuseVolumeWork(r.Context(), w, serviceName) {
		return
	}
	if rt.refuseSharedVolumeRestore(w, r, serviceName, dockerVolumeName) {
		return
	}
	if code, detail, err := rt.downHold(r.Context(), serviceName); err != nil {
		rt.internalError(w, "api: trigger volume restore: look for running moves failed", err, slog.String("service", serviceName))
		return
	} else if code == holdMoving {
		writeError(w, http.StatusConflict, detail)
		return
	}
	excluded, err := rt.backupExcludedPaths(r.Context(), hist.ID)
	if err != nil {
		rt.internalError(w, "api: trigger volume restore: load excluded paths failed", err, slog.String("backup_id", hist.ID))
		return
	}
	if len(excluded) > 0 && !req.AcceptExcluded {
		writeJSON(w, http.StatusConflict, volumeRestoreRefusal{
			Error:         fmt.Sprintf("this backup left out %s, so the current files there would be deleted and not come back; confirm that to restore", strings.Join(excluded, ", ")),
			Code:          codeBackupExcludedPaths,
			ExcludedPaths: excluded,
		})
		return
	}

	historyID, err := randomRestoreHistoryID()
	if err != nil {
		rt.internalError(w, "api: trigger volume restore: generate id failed", err)
		return
	}

	runCtx := backup.WithAppStopper(rt.volumeRestoreContext(r.Context()), rt.stopAppForRestore)
	go func() { //nolint:gosec // deliberately not r.Context(): it is cancelled the moment this handler returns, the same reasoning handleTriggerRestore's own goroutine gives
		defer safego.RecoverThen("volume restore", func() { rt.failRestoreRun(historyID) })
		if err := rt.serviceVolumeRestoreRunner.RunVolumeRestore(runCtx, historyID, serviceName, volumeName, dockerVolumeName, req.BackupID); err != nil {
			rt.logger.Error("api: volume restore run failed", slog.String("error", err.Error()), slog.String("id", historyID), slog.String("service", serviceName), slog.String("volume", volumeName))
		}
	}()

	writeJSON(w, http.StatusAccepted, restoreHistoryResource{
		ID:              historyID,
		ServiceName:     serviceName,
		VolumeName:      volumeName,
		BackupHistoryID: req.BackupID,
		Status:          store.BackupStatusRunning,
	})
}

// refuseSharedVolumeRestore stops an in place restore of a volume that another app also
// mounts, since the restore would replace that app's files too.
func (rt *Router) refuseSharedVolumeRestore(w http.ResponseWriter, r *http.Request, serviceName, volume string) bool {
	other, err := rt.otherVolumeMounter(r.Context(), serviceName, volume)
	if err != nil {
		rt.internalError(w, "api: trigger volume restore: list apps failed", err, slog.String("volume", volume))
		return true
	}
	if other != "" {
		writeError(w, http.StatusConflict, sharedVolumeRestoreMessage(volume))
		return true
	}
	return false
}

// otherVolumeMounter names another app mounting the volume, or "". Services of one compose app may share it.
func (rt *Router) otherVolumeMounter(ctx context.Context, serviceName, volume string) (string, error) {
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return "", fmt.Errorf("list apps: %w", err)
	}
	other, _ := store.ServiceVolumeOwnerConflict(services, serviceName, volume)
	return other, nil
}

func sharedVolumeRestoreMessage(volume string) string {
	return fmt.Sprintf("volume %q is also mounted by another app: restore it as a new volume instead", volume)
}

// handleListVolumeRestoreHistory handles
// GET /api/v1/apps/{name}/volumes/{volume}/restores, the volume
// counterpart of handleListRestoreHistory (restore.go).
func (rt *Router) handleListVolumeRestoreHistory(w http.ResponseWriter, r *http.Request) {
	serviceName := r.PathValue("name")
	volumeName := r.PathValue("volume")

	if _, ok := rt.loadServiceVolume(w, r, serviceName, volumeName, "api: list volume restore history: load service failed"); !ok {
		return
	}

	history, err := rt.serviceVolumeRestoreHistory.ListServiceVolumeRestoreHistory(r.Context(), serviceName, volumeName)
	if err != nil {
		rt.internalError(w, "api: list volume restore history failed", err, slog.String("service", serviceName), slog.String("volume", volumeName))
		return
	}
	out := make([]restoreHistoryResource, 0, len(history))
	for _, h := range history {
		out = append(out, toRestoreHistoryResource(h))
	}
	writeJSON(w, http.StatusOK, pageQueryDefault(w, r, out, ctxListMaxLimit(r.Context())))
}
