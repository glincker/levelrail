package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/ids"
)

// VolumeCloneRestoreHistoryStore is the store surface the volume
// clone-restore history handler needs, the app service volume counterpart
// of CloneRestoreHistoryStore (database_clone_restore.go).
type VolumeCloneRestoreHistoryStore interface {
	ListVolumeCloneRestoresPage(ctx context.Context, serviceName, volumeName string, limit, offset int) ([]store.VolumeCloneRestore, error)
	CountVolumeCloneRestores(ctx context.Context, serviceName, volumeName string) (int, error)
}

// VolumeCloneRestoreRunner is the surface the volume clone-restore handler needs, satisfied by *backup.VolumeCloneRestoreRunner.
type VolumeCloneRestoreRunner interface {
	RunVolumeCloneRestore(ctx context.Context, historyID, sourceServiceName, sourceVolumeName, newVolumeName, backupHistoryID string) error
}

// volumeCloneRestoreResource is the wire shape for one "restore as new
// volume" attempt.
type volumeCloneRestoreResource struct {
	ID                string `json:"id"`
	SourceServiceName string `json:"source_service_name"`
	SourceVolumeName  string `json:"source_volume_name"`
	NewVolumeName     string `json:"new_volume_name"`
	BackupHistoryID   string `json:"backup_history_id"`
	Status            string `json:"status"`
	Error             string `json:"error,omitempty"`
	StartedAt         string `json:"started_at"`
	FinishedAt        string `json:"finished_at,omitempty"`
}

func toVolumeCloneRestoreResource(h store.VolumeCloneRestore) volumeCloneRestoreResource {
	return volumeCloneRestoreResource{
		ID:                h.ID,
		SourceServiceName: h.SourceServiceName,
		SourceVolumeName:  h.SourceVolumeName,
		NewVolumeName:     h.NewVolumeName,
		BackupHistoryID:   h.BackupHistoryID,
		Status:            h.Status,
		Error:             h.Error,
		StartedAt:         h.StartedAt,
		FinishedAt:        h.FinishedAt,
	}
}

// volumeCloneRestoreRequest is
// POST /api/v1/apps/{name}/volumes/{volume}/restore-as-new's body.
// NewVolumeName is optional: left blank, defaultVolumeCloneName mints one. A
// chosen name must carry the app's own prefix and be unused on its node.
type volumeCloneRestoreRequest struct {
	BackupID      string `json:"backup_id"`
	NewVolumeName string `json:"new_volume_name,omitempty"`
}

// handleVolumeCloneRestore creates a new standalone Docker volume from a succeeded backup and never touches the live volume.
// It needs AbilityWriteSensitive, not AbilityRoot, because it never overwrites anything.
func (rt *Router) handleVolumeCloneRestore(w http.ResponseWriter, r *http.Request) {
	if rt.volumeCloneRestoreRunner == nil {
		writeError(w, http.StatusNotImplemented, "restores are not configured on this control plane (no master key set)")
		return
	}

	serviceName := r.PathValue("name")
	volumeName := r.PathValue("volume")

	if _, ok := rt.loadServiceVolume(w, r, serviceName, volumeName, "api: volume clone restore: load service failed"); !ok {
		return
	}

	var req volumeCloneRestoreRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.BackupID == "" {
		writeError(w, http.StatusBadRequest, "backup_id is required")
		return
	}

	bh, err := rt.backupHistory.GetBackupHistory(r.Context(), req.BackupID)
	if errors.Is(err, store.ErrBackupHistoryNotFound) {
		writeError(w, http.StatusNotFound, "backup not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: volume clone restore: load backup history failed", err, slog.String("backup_id", req.BackupID))
		return
	}
	if bh.ServiceName != serviceName || bh.VolumeName != volumeName {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("backup %q was not taken from %s/%s", req.BackupID, serviceName, volumeName))
		return
	}
	if rt.refuseForeignVolumeBackup(w, r, serviceName, bh) {
		return
	}
	if bh.Status != store.BackupStatusSucceeded {
		writeError(w, http.StatusConflict, fmt.Sprintf("backup %q has status %q, only a succeeded backup can be restored from", req.BackupID, bh.Status))
		return
	}
	if err := backup.RefuseEmptyBackup(bh); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}

	newVolumeName, explicit, ok := rt.chooseRestoreVolumeName(w, volumeRestoreToRequest{NewVolumeName: req.NewVolumeName}, serviceName, volumeName, serviceName)
	if !ok || (explicit && rt.refuseTakenCloneName(w, r, serviceName, newVolumeName)) {
		return
	}

	historyID, err := randomVolumeCloneRestoreID()
	if err != nil {
		rt.internalError(w, "api: volume clone restore: generate id failed", err)
		return
	}

	go func() { //nolint:gosec // deliberately not r.Context(): it is cancelled the moment this handler returns, the same reasoning handleCloneRestore's own goroutine gives
		defer safego.RecoverThen("volume clone restore", func() { rt.failVolumeCloneRestoreRun(historyID) })
		if err := rt.volumeCloneRestoreRunner.RunVolumeCloneRestore(context.Background(), historyID, serviceName, volumeName, newVolumeName, req.BackupID); err != nil {
			rt.logger.Error("api: volume clone restore run failed", slog.String("error", err.Error()), slog.String("id", historyID), slog.String("service", serviceName), slog.String("volume", volumeName))
		}
	}()

	writeJSON(w, http.StatusAccepted, volumeCloneRestoreResource{
		ID:                historyID,
		SourceServiceName: serviceName,
		SourceVolumeName:  volumeName,
		NewVolumeName:     newVolumeName,
		BackupHistoryID:   req.BackupID,
		Status:            store.BackupStatusRunning,
	})
}

// refuseTakenCloneName checks a chosen name on the node the app's volumes live on.
func (rt *Router) refuseTakenCloneName(w http.ResponseWriter, r *http.Request, serviceName, name string) bool {
	if rt.backupProtection == nil || rt.execRuntime == nil {
		writeError(w, http.StatusConflict, msgVolumeNameUnconfirmed)
		return true
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), serviceName)
	if err != nil {
		rt.internalError(w, "api: volume clone restore: load app failed", err, slog.String("name", serviceName))
		return true
	}
	nodeRuntime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		rt.logger.Error("api: volume clone restore: resolve node runtime failed", slog.String("error", err.Error()), slog.String("node_id", svc.NodeID))
		writeError(w, http.StatusBadGateway, "the app's node is not currently reachable")
		return true
	}
	return rt.refuseTakenVolumeName(w, r, nodeRuntime, name, serviceName, true) || rt.refuseSharedPrefixName(w, r, serviceName, name)
}

// refuseSharedPrefixName refuses a chosen name another app could also resolve a volume to,
// for example "app-web-api-x" is both web-api's "x" and web's "api-x".
func (rt *Router) refuseSharedPrefixName(w http.ResponseWriter, r *http.Request, serviceName, name string) bool {
	services, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: volume clone restore: list apps failed", err, slog.String("volume", name))
		return true
	}
	if len(prefixMatches(name, serviceName, services)) == 0 {
		return false
	}
	writeError(w, http.StatusConflict, fmt.Sprintf("volume %q also fits the volume names of another app: leave new_volume_name empty to get a generated name", name))
	return true
}

// prefixMatches lists the services outside owner's app whose volume prefix name carries.
func prefixMatches(name, owner string, services []store.DesiredService) []store.DesiredService {
	appID := ""
	for _, s := range services {
		if s.Name == owner {
			appID = s.AppID
		}
	}
	var out []store.DesiredService
	for _, s := range services {
		if s.Name == owner || (appID != "" && s.AppID == appID) {
			continue
		}
		if strings.HasPrefix(name, restoreVolumePrefix(s.Name)) {
			out = append(out, s)
		}
	}
	return out
}

func (rt *Router) handleListVolumeCloneRestores(w http.ResponseWriter, r *http.Request) {
	serviceName := r.PathValue("name")
	volumeName := r.PathValue("volume")

	if _, ok := rt.loadServiceVolume(w, r, serviceName, volumeName, "api: list volume clone restores: load service failed"); !ok {
		return
	}

	limit, offset := pageWindow(r, ctxListMaxLimit(r.Context()))
	history, err := rt.volumeCloneRestoreHistory.ListVolumeCloneRestoresPage(r.Context(), serviceName, volumeName, limit, offset)
	total, cerr := rt.volumeCloneRestoreHistory.CountVolumeCloneRestores(r.Context(), serviceName, volumeName)
	if err == nil {
		err = cerr
	}
	if err != nil {
		rt.internalError(w, "api: list volume clone restores failed", err, slog.String("service", serviceName), slog.String("volume", volumeName))
		return
	}
	setTotalCount(w, total)
	out := make([]volumeCloneRestoreResource, 0, len(history))
	for _, h := range history {
		out = append(out, toVolumeCloneRestoreResource(h))
	}
	writeJSON(w, http.StatusOK, out)
}

// Embeds the source service and volume so the lineage shows in docker volume ls, plus a random suffix to avoid collisions.
func defaultVolumeCloneName(serviceName, volumeName string) (string, error) {
	suffix, err := randomHexSuffix()
	if err != nil {
		return "", fmt.Errorf("generate default volume name: %w", err)
	}
	return "clone-" + serviceName + "-" + volumeName + "-" + suffix, nil
}

func randomHexSuffix() (string, error) {
	return ids.Hex(6)
}

// The vcr_ prefix keeps these IDs distinct from database clone-restore and restore-history IDs in logs.
func randomVolumeCloneRestoreID() (string, error) {
	s, err := ids.URL(9)
	if err != nil {
		return "", fmt.Errorf("api: generate volume clone restore id: %w", err)
	}
	return "vcr_" + s, nil
}
