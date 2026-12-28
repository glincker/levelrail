package api

import (
	"context"
	"log/slog"
	"net/http"
	"sync"

	"github.com/glincker/levelrail/internal/hostdisk"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const diskGrowConfirm = "GROW"

const diskGrowRemote = "growing a disk is only supported on the control plane server; on another server use your provider's resize steps and growpart"

var diskGrowMu sync.Mutex

type nodeDiskGrowResource struct {
	NodeID string `json:"node_id"`
	hostdisk.Plan
	Applied bool `json:"applied"`
}

type nodeDiskGrowRequest struct {
	Confirm string       `json:"confirm"`
	StepUp  *stepUpProof `json:"step_up,omitempty"`
}

func (rt *Router) diskGrowPlan(w http.ResponseWriter, r *http.Request, h hostdisk.Host) (nodeDiskGrowResource, bool) {
	// ref: 1df0ee6f4c00
	id := r.PathValue("id")
	if !rt.isLocalGuardNode(id) {
		writeError(w, http.StatusNotImplemented, diskGrowRemote)
		return nodeDiskGrowResource{}, false
	}
	minUnused := int64(rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyNodesDiskGrowMinUnused)) << 20
	plan, err := hostdisk.Inspect(r.Context(), h, minUnused)
	if err != nil {
		rt.logger.Warn("api: disk grow: inspect failed", slog.String("error", err.Error()))
		writeError(w, http.StatusNotImplemented, "the disk layout of this server could not be read")
		return nodeDiskGrowResource{}, false
	}
	return nodeDiskGrowResource{NodeID: id, Plan: plan}, true
}

// handleGetNodeDiskGrow handles GET /api/v1/nodes/{id}/disk/grow and changes nothing.
func (rt *Router) handleGetNodeDiskGrow(w http.ResponseWriter, r *http.Request) {
	if res, ok := rt.diskGrowPlan(w, r, hostdisk.System{}); ok {
		writeJSON(w, http.StatusOK, res)
	}
}

// handleApplyNodeDiskGrow grows the partition and filesystem after a typed confirmation.
func (rt *Router) handleApplyNodeDiskGrow(w http.ResponseWriter, r *http.Request) {
	var req nodeDiskGrowRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.Confirm != diskGrowConfirm {
		writeError(w, http.StatusBadRequest, "confirm must be "+diskGrowConfirm)
		return
	}
	if _, ok := rt.stepUpOwner(w, r, req.StepUp, hostActionsStepUpApp, "grow the disk", "growing the disk"); !ok {
		return
	}
	if !diskGrowMu.TryLock() {
		writeError(w, http.StatusConflict, "a disk grow is already running")
		return
	}
	defer diskGrowMu.Unlock()
	res, ok := rt.diskGrowPlan(w, r, hostdisk.System{})
	if !ok {
		return
	}
	if !res.CanGrow {
		writeError(w, http.StatusConflict, res.Reason)
		return
	}
	// A client that disconnects must not kill a half finished grow.
	if err := hostdisk.Grow(context.WithoutCancel(r.Context()), hostdisk.System{}, res.Plan); err != nil {
		rt.logger.Error("api: disk grow failed", slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	res.Applied = true
	writeJSON(w, http.StatusOK, res)
}
