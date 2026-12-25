package api

import (
	"context"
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

// Previous node copies are not tracked and there is no remote remove, so the response says so.
const volumeWipeNote = "The volume was deleted on the node the app runs on and is created empty the next time the app starts. Copies left on other nodes the app ran on earlier are not removed."

// handleVolumeWipe deletes a stopped app's volume data after the exact volume name and a fresh step-up.
// POST /api/v1/apps/{name}/volumes/{volume}/wipe; a running app is refused, never stopped here.
func (rt *Router) handleVolumeWipe(w http.ResponseWriter, r *http.Request) {
	// ref: 2e2d59050a10
	app, vol := r.PathValue("name"), r.PathValue("volume")
	// Every outcome, refusals included, leaves one audit row with its final status.
	sc := &statusCapture{ResponseWriter: w}
	w = sc
	defer func() {
		rec := recover()
		status := sc.status
		if rec != nil {
			status = http.StatusInternalServerError
		} else if status == 0 {
			status = http.StatusOK
		}
		rt.auditVolumeTransfer(r, AuditActionVolumeWipe, app, vol, backup.TransferStats{}, status)
		if rec != nil {
			panic(rec)
		}
	}()

	dockerVolume, ok := rt.loadServiceVolume(w, r, app, vol, "api: volume wipe: load service failed")
	if !ok {
		return
	}
	var req volumeWipeRequest
	if !decodeReqLimit(w, r, &req, stepUpBodyLimit) {
		return
	}
	if strings.TrimSpace(req.ConfirmName) != vol {
		writeError(w, http.StatusBadRequest, "confirm_name must be the exact volume name")
		return
	}
	if rt.refuseIfProtected(w, r, app) || rt.refuseIfProtectedEnvironment(w, r, app, hintVolumeDataProtected) {
		return
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), app)
	if err != nil {
		rt.internalError(w, "api: volume wipe: load app failed", err, slog.String("name", app))
		return
	}
	if !svc.Suspended {
		writeError(w, http.StatusConflict, "stop the app before wiping its volume")
		return
	}
	if msg, err := rt.volumeOwnerProblem(r.Context(), *svc, dockerVolume); err != nil {
		rt.internalError(w, "api: volume wipe: owner check failed", err, slog.String("name", app))
		return
	} else if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	if protected, err := rt.volumeProtectedPaths(r.Context(), dockerVolume); err != nil {
		rt.internalError(w, "api: volume wipe: protected path check failed", err, slog.String("name", app))
		return
	} else if protected != nil {
		writeError(w, http.StatusForbidden, msgVolumePathProtected)
		return
	}
	if rt.volumeTransfers.importing(app) {
		writeError(w, http.StatusConflict, "a volume import is running for this app: wait for it to finish")
		return
	}
	if rt.refuseVolumeWork(r.Context(), w, app) {
		return
	}
	// An already removed volume is answered before the password step-up is spent on it.
	if rt.orphanedVolumes != nil && rt.volumeGoneOnNode(r.Context(), svc.NodeID, dockerVolume) {
		writeError(w, http.StatusConflict, "this volume was already deleted and is created empty the next time the app starts")
		return
	}
	scope := volumeWipeStepUpPrefix + app
	if !rt.stepUpOwnerOnce(w, r, req.StepUp, scope, "wipe a volume", "wiping a volume") {
		return
	}
	if rt.orphanedVolumes == nil {
		writeError(w, http.StatusNotImplemented, "volume removal is not configured on this control plane")
		return
	}
	if err := rt.removeNodeVolume(r.Context(), svc.NodeID, dockerVolume); err != nil {
		rt.logger.Warn("api: volume wipe failed", slog.String("error", err.Error()), slog.String("name", app))
		if strings.Contains(strings.ToLower(err.Error()), "in use") {
			writeError(w, http.StatusConflict, "the volume is still attached to a container: wait for the app to finish stopping")
			return
		}
		writeError(w, http.StatusBadGateway, "the node could not delete the volume")
		return
	}
	writeJSON(w, http.StatusOK, volumeWipeResource{App: app, Volume: vol, Note: volumeWipeNote})
}

// volumeGoneOnNode is true only when the node answered and the volume is not listed; an unreachable node proceeds.
func (rt *Router) volumeGoneOnNode(ctx context.Context, nodeID, vol string) bool {
	ctx, cancel := context.WithTimeout(ctx, leftoverVolumeTimeout())
	defer cancel()
	vols, err := rt.listNodeVolumes(ctx, nodeID)
	if err != nil {
		return false
	}
	for _, v := range vols {
		if v.Name == vol {
			return false
		}
	}
	return true
}
