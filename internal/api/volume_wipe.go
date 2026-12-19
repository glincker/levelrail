package api

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/backup"
)

// AuditActionVolumeWipe records a volume's data being deleted.
const AuditActionVolumeWipe = "volume.wipe"

// volumeWipeStepUpPrefix scopes the fresh step-up to one app's volume wipes.
const volumeWipeStepUpPrefix = "volume-wipe:"

type volumeWipeRequest struct {
	ConfirmName string       `json:"confirm_name"`
	StepUp      *stepUpProof `json:"step_up,omitempty"`
}

type volumeWipeResource struct {
	App    string `json:"app"`
	Volume string `json:"volume"`
	Note   string `json:"note"`
}

type volumeGrowApplyRequest struct {
	Size string `json:"size"`
}

const (
	volumeGrowUnsupported = "this volume uses the local Docker driver, which has no size limit to raise: it can already grow until the node disk is full. Use growth-check to compare a size with the free disk, or move the data to a bigger disk with volumes export and import."
	volumeWipeNote        = "The volume was deleted and is created empty the next time the app starts."
)

// handleVolumeGrow refuses to raise a volume's size limit where the driver has none, with the reason.
// POST /api/v1/apps/{name}/volumes/{volume}/grow; local Docker volumes carry no quota, so it never resizes.
func (rt *Router) handleVolumeGrow(w http.ResponseWriter, r *http.Request) {
	app, vol := r.PathValue("name"), r.PathValue("volume")
	if _, ok := rt.loadServiceVolume(w, r, app, vol, "api: volume grow: load service failed"); !ok {
		return
	}
	var req volumeGrowApplyRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if _, err := parseVolumeSize(req.Size); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeCodedError(w, http.StatusConflict, "volume_grow_unsupported", volumeGrowUnsupported)
}

// handleVolumeWipe deletes a stopped app's volume data after the exact volume name and a fresh step-up.
// POST /api/v1/apps/{name}/volumes/{volume}/wipe; a running app is refused, never stopped here.
func (rt *Router) handleVolumeWipe(w http.ResponseWriter, r *http.Request) {
	app, vol := r.PathValue("name"), r.PathValue("volume")
	dockerVolume, ok := rt.loadServiceVolume(w, r, app, vol, "api: volume wipe: load service failed")
	if !ok {
		return
	}
	var req volumeWipeRequest
	if !decodeReqLimit(w, r, &req, stepUpBodyLimit) {
		return
	}
	fail := func(status int, msg string) {
		rt.auditVolumeTransfer(r, AuditActionVolumeWipe, app, vol, backup.TransferStats{}, status)
		writeError(w, status, msg)
	}
	if strings.TrimSpace(req.ConfirmName) != vol {
		fail(http.StatusBadRequest, "confirm_name must be the exact volume name")
		return
	}
	if rt.refuseIfProtected(w, r, app) {
		return
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), app)
	if err != nil {
		rt.internalError(w, "api: volume wipe: load app failed", err, slog.String("name", app))
		return
	}
	if !svc.Suspended {
		fail(http.StatusConflict, "stop the app before wiping its volume")
		return
	}
	if msg, err := rt.volumeOwnerProblem(r.Context(), *svc, dockerVolume); err != nil {
		rt.internalError(w, "api: volume wipe: owner check failed", err, slog.String("name", app))
		return
	} else if msg != "" {
		fail(http.StatusConflict, msg)
		return
	}
	if protected, err := rt.volumeProtectedPaths(r.Context(), dockerVolume); err != nil {
		rt.internalError(w, "api: volume wipe: protected path check failed", err, slog.String("name", app))
		return
	} else if protected != nil {
		fail(http.StatusForbidden, msgVolumePathProtected)
		return
	}
	if rt.volumeTransfers.importing(app) {
		fail(http.StatusConflict, "a volume import is running for this app: wait for it to finish")
		return
	}
	if _, ok := rt.stepUpOwner(w, r, req.StepUp, volumeWipeStepUpPrefix+app, "wipe a volume", "wiping a volume"); !ok {
		return
	}
	if rt.orphanedVolumes == nil {
		fail(http.StatusNotImplemented, "volume removal is not configured on this control plane")
		return
	}
	if err := rt.removeNodeVolume(r.Context(), svc.NodeID, dockerVolume); err != nil {
		rt.logger.Warn("api: volume wipe failed", slog.String("error", err.Error()), slog.String("name", app))
		status, msg := http.StatusBadGateway, "the node could not delete the volume"
		if strings.Contains(strings.ToLower(err.Error()), "in use") {
			status, msg = http.StatusConflict, "the volume is still attached to a container: wait for the app to finish stopping"
		}
		fail(status, msg)
		return
	}
	rt.auditVolumeTransfer(r, AuditActionVolumeWipe, app, vol, backup.TransferStats{}, http.StatusOK)
	writeJSON(w, http.StatusOK, volumeWipeResource{App: app, Volume: vol, Note: volumeWipeNote})
}
