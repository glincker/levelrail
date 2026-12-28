package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func (rt *Router) handleProxmoxBackups(w http.ResponseWriter, r *http.Request) {
	// ref: fcfc32458087
	ctx := r.Context()
	cfg, err := rt.proxmoxConfig(ctx)
	if err != nil {
		rt.proxmoxError(w, "api: proxmox backups", err)
		return
	}
	out, err := rt.proxmoxClient(ctx, cfg).Backups(ctx,
		rt.runtimeSettings.Duration(ctx, runtimesettings.KeyProxmoxStaleAfter),
		rt.runtimeSettings.Int(ctx, runtimesettings.KeyProxmoxTaskLimit), time.Now())
	if err != nil {
		rt.proxmoxError(w, "api: proxmox backups failed", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleProxmoxBackupNow(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[struct {
		VMID    int    `json:"vmid"`
		Storage string `json:"storage"`
		Confirm string `json:"confirm"`
	}](w, r, proxmoxBodyLimit)
	if !ok {
		return
	}
	if req.VMID <= 0 || req.Storage == "" || req.Confirm != strconv.Itoa(req.VMID) {
		writeError(w, http.StatusBadRequest, "vmid and storage are required, and confirm must equal the vmid")
		return
	}
	ctx := r.Context()
	cfg, err := rt.proxmoxConfig(ctx)
	if err != nil {
		rt.proxmoxError(w, "api: proxmox backup now", err)
		return
	}
	task, err := rt.proxmoxClient(ctx, cfg).StartBackup(ctx, req.VMID, req.Storage)
	if err != nil {
		rt.proxmoxError(w, "api: proxmox backup now failed", err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"task": task})
}
