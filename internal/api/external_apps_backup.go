package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"sort"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envExternalAppBackupRows     = "APP_EXTERNAL_APP_BACKUP_ROWS"
	defaultExternalAppBackupRows = 5
)

type externalAppVolume struct {
	Name      string                  `json:"name"`
	Container string                  `json:"container"`
	Path      string                  `json:"path"`
	Backups   []backupHistoryResource `json:"backups"`
	// Skipped marks a host directory mount that is not backed up; Source is its host path.
	Skipped bool   `json:"skipped,omitempty"`
	Source  string `json:"source,omitempty"`
}

// includeSkipped is opt-in, so existing readers still get named volumes only.
const includeSkipped = "skipped"

// externalVolumes loads the app and the named volumes its containers mount right now.
func (rt *Router) externalVolumes(w http.ResponseWriter, r *http.Request) (store.ExternalApp, []externalAppVolume, bool) {
	if !rt.externalAppCaller(w, r) {
		return store.ExternalApp{}, nil, false
	}
	a, ok := rt.loadExternalApp(w, r)
	if !ok {
		return a, nil, false
	}
	_, all, ok := rt.externalHost(w, r)
	if !ok {
		return a, nil, false
	}
	_, hosts, err := rt.adoptHostContainers(r.Context())
	if err != nil {
		rt.logger.Error("api: external app: read volumes failed", slog.String("app", a.Name), slog.String("error", err.Error()))
		writeError(w, http.StatusServiceUnavailable, "docker is not available on this control plane")
		return a, nil, false
	}
	members := externalMembers(a, all)
	volumes := externalVolumesOf(members, hosts)
	if r.Method == http.MethodGet && r.URL.Query().Get("include") == includeSkipped {
		volumes = append(volumes, externalSkippedMounts(members, hosts)...)
	}
	return a, volumes, true
}

func externalVolumesOf(members []docker.ContainerState, hosts []docker.HostContainer) []externalAppVolume {
	out := []externalAppVolume{}
	for _, h := range hosts {
		if !slices.ContainsFunc(members, func(c docker.ContainerState) bool { return c.ID == h.ID }) {
			continue
		}
		for _, m := range h.Mounts {
			if m.Type != "volume" || m.Name == "" || slices.ContainsFunc(out, func(v externalAppVolume) bool { return v.Name == m.Name }) {
				continue
			}
			out = append(out, externalAppVolume{Name: m.Name, Container: h.Name, Path: m.Target, Backups: []backupHistoryResource{}})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// externalSkippedMounts lists the bind mounts no volume backup covers.
func externalSkippedMounts(members []docker.ContainerState, hosts []docker.HostContainer) []externalAppVolume {
	out := []externalAppVolume{}
	for _, h := range hosts {
		if !slices.ContainsFunc(members, func(c docker.ContainerState) bool { return c.ID == h.ID }) {
			continue
		}
		for _, m := range h.Mounts {
			if m.Type != "bind" || slices.ContainsFunc(out, func(v externalAppVolume) bool { return v.Source == m.Source && v.Path == m.Target }) {
				continue
			}
			out = append(out, externalAppVolume{Container: h.Name, Path: m.Target, Source: m.Source, Skipped: true, Backups: []backupHistoryResource{}})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Source < out[j].Source })
	return out
}

// externalVolume is externalVolumes narrowed to the {volume} path value.
func (rt *Router) externalVolume(w http.ResponseWriter, r *http.Request) (store.ExternalApp, string, bool) {
	a, volumes, ok := rt.externalVolumes(w, r)
	if !ok {
		return a, "", false
	}
	want := r.PathValue("volume")
	if !slices.ContainsFunc(volumes, func(v externalAppVolume) bool { return v.Name == want }) {
		writeError(w, http.StatusNotFound, "this app has no such volume")
		return a, "", false
	}
	return a, want, true
}

func (rt *Router) externalVolumeHistory(ctx context.Context, app, volume string) ([]backupHistoryResource, error) {
	history, err := rt.serviceVolumeBackupHistory.ListServiceVolumeBackupHistory(ctx, backup.ExternalOwner(app), volume, envInt(envExternalAppBackupRows, defaultExternalAppBackupRows), nil)
	if err != nil {
		return nil, fmt.Errorf("list history of volume %s: %w", volume, err)
	}
	out := make([]backupHistoryResource, 0, len(history))
	for _, h := range history {
		out = append(out, toBackupHistoryResource(h))
	}
	return out, nil
}

// handleListExternalAppVolumes handles GET /api/v1/external-apps/{name}/volumes.
func (rt *Router) handleListExternalAppVolumes(w http.ResponseWriter, r *http.Request) {
	a, volumes, ok := rt.externalVolumes(w, r)
	if !ok {
		return
	}
	for i := range volumes {
		if volumes[i].Skipped {
			continue
		}
		history, err := rt.externalVolumeHistory(r.Context(), a.Name, volumes[i].Name)
		if err != nil {
			rt.internalError(w, "api: external app backups failed", err, slog.String("app", a.Name))
			return
		}
		volumes[i].Backups = history
	}
	writeJSON(w, http.StatusOK, volumes)
}

// handleBackupExternalAppVolume handles POST /api/v1/external-apps/{name}/volumes/{volume}/backups.
func (rt *Router) handleBackupExternalAppVolume(w http.ResponseWriter, r *http.Request) {
	if rt.serviceVolumeBackupRunner == nil {
		writeError(w, http.StatusNotImplemented, "backups are not configured on this control plane (no master key set)")
		return
	}
	a, volume, ok := rt.externalVolume(w, r)
	if !ok {
		return
	}
	var req triggerVolumeBackupRequest
	if !decodeReq(w, r, &req) {
		return
	}
	owner := backup.ExternalOwner(a.Name)
	if busy, ok := rt.serviceVolumeBackupRunner.(volumeBackupBusyChecker); ok && busy.VolumeBackupRunning(owner, volume) {
		writeError(w, http.StatusConflict, "another backup of this volume is running")
		return
	}
	historyID, ok := rt.prepareBackupTrigger(w, r, req.TargetID, "api: back up external app volume")
	if !ok {
		return
	}
	go func() { //nolint:gosec // the backup outlives the request
		if err := rt.serviceVolumeBackupRunner.RunVolumeBackup(context.Background(), historyID, owner, volume, volume, req.TargetID, ""); err != nil {
			rt.logger.Error("api: external app volume backup failed", slog.String("error", err.Error()), slog.String("id", historyID), slog.String("app", a.Name), slog.String("volume", volume))
		}
	}()
	writeJSON(w, http.StatusAccepted, backupHistoryResource{
		ID: historyID, ServiceName: owner, VolumeName: volume, TargetID: req.TargetID, Status: store.BackupStatusRunning,
	})
}

// handleDownloadExternalAppBackup handles GET .../volumes/{volume}/backups/{historyId}/download.
// History stays readable after the containers are gone, so it does not look at Docker.
func (rt *Router) handleDownloadExternalAppBackup(w http.ResponseWriter, r *http.Request) {
	if !rt.externalAppCaller(w, r) {
		return
	}
	if rt.backupDownloader == nil {
		writeError(w, http.StatusNotImplemented, "backups are not configured on this control plane (no master key set)")
		return
	}
	a, ok := rt.loadExternalApp(w, r)
	if !ok {
		return
	}
	id := r.PathValue("historyId")
	h, err := rt.backupHistory.GetBackupHistory(r.Context(), id)
	if errors.Is(err, store.ErrBackupHistoryNotFound) || (err == nil && (h.ServiceName != backup.ExternalOwner(a.Name) || h.VolumeName != r.PathValue("volume"))) {
		writeError(w, http.StatusNotFound, "backup not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: download external app backup: load failed", err, slog.String("backup_id", id))
		return
	}
	if h.Status != store.BackupStatusSucceeded {
		writeError(w, http.StatusConflict, fmt.Sprintf("backup %q has status %q, only a succeeded backup can be downloaded", id, h.Status))
		return
	}
	stream, err := rt.backupDownloader.Download(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: download external app backup failed", err, slog.String("backup_id", id))
		return
	}
	defer func() { _ = stream.Close() }()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", a.Name+"-"+volumeDownloadFilename(h)))
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, stream); err != nil {
		rt.logger.Error("api: download external app backup: stream failed", slog.String("error", err.Error()), slog.String("backup_id", id))
	}
}
