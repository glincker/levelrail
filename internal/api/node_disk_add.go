package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/hostdisk"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// maxDiskFormatBody bounds the format request.
const maxDiskFormatBody = 1 << 10

type hostDisks interface {
	Unsupported() string
	List(ctx context.Context) ([]hostdisk.Disk, error)
	Plan(ctx context.Context, name, base string) (hostdisk.FormatPlan, error)
	Apply(ctx context.Context, name, base, fingerprint string) (hostdisk.FormatPlan, error)
}

// newHostDisks is swapped in tests.
var newHostDisks = func() hostDisks { return hostdisk.NewFormatter() }

type nodeDisksResource struct {
	Supported bool            `json:"supported"`
	Reason    string          `json:"reason,omitempty"`
	Disks     []hostdisk.Disk `json:"disks"`
}

func (rt *Router) registerDiskAddRoutes(mux *http.ServeMux) {
	// ref: 4e096387c91e
	// Disks of this server and which of them are empty enough to add.
	mux.HandleFunc("GET /api/v1/nodes/{id}/disks", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleListNodeDisks))
	// Preview of the commands that would format and mount one empty disk.
	mux.HandleFunc("GET /api/v1/nodes/{id}/disks/{disk}/plan", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handlePlanNodeDisk))
	// Format and mount an empty disk, after the disk name is typed as confirmation.
	mux.HandleFunc("POST /api/v1/nodes/{id}/disks/{disk}/format", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleFormatNodeDisk))
}

// localDiskNode loads the node and reports why its disks cannot be touched.
func (rt *Router) localDiskNode(w http.ResponseWriter, r *http.Request) (hostDisks, string, bool) {
	id := r.PathValue("id")
	n, err := rt.nodes.GetNode(r.Context(), id)
	if errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return nil, "", false
	} else if err != nil {
		rt.internalError(w, "api: node disks: load node failed", err, slog.String("node_id", id))
		return nil, "", false
	}
	if !rt.isLocalNodeRecord(n) {
		return nil, "disks can only be added on the control plane server for now", true
	}
	h := newHostDisks()
	return h, h.Unsupported(), true
}

func (rt *Router) diskMountBase(ctx context.Context) string {
	return rt.runtimeSettings.String(ctx, runtimesettings.KeyHostDiskMountBase)
}

func (rt *Router) handleListNodeDisks(w http.ResponseWriter, r *http.Request) {
	h, reason, ok := rt.localDiskNode(w, r)
	if !ok {
		return
	}
	out := nodeDisksResource{Supported: reason == "", Reason: reason, Disks: []hostdisk.Disk{}}
	if h != nil {
		disks, err := h.List(r.Context())
		if err != nil {
			out.Supported, out.Reason = false, err.Error()
		} else {
			out.Disks = disks
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) writeDiskError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, hostdisk.ErrUnknownDisk):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, hostdisk.ErrNotEmpty), errors.Is(err, hostdisk.ErrChanged), errors.Is(err, hostdisk.ErrUnsupported):
		writeError(w, http.StatusConflict, err.Error())
	default:
		rt.internalError(w, "api: node disks: failed", err)
	}
}

func (rt *Router) handlePlanNodeDisk(w http.ResponseWriter, r *http.Request) {
	h, reason, ok := rt.localDiskNode(w, r)
	if !ok {
		return
	}
	if reason != "" {
		writeError(w, http.StatusConflict, reason)
		return
	}
	p, err := h.Plan(r.Context(), r.PathValue("disk"), rt.diskMountBase(r.Context()))
	if err != nil {
		rt.writeDiskError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (rt *Router) handleFormatNodeDisk(w http.ResponseWriter, r *http.Request) {
	body, ok := decodeJSON[struct {
		Confirm     string `json:"confirm"`
		Fingerprint string `json:"fingerprint"`
	}](w, r, maxDiskFormatBody)
	if !ok {
		return
	}
	h, reason, ok := rt.localDiskNode(w, r)
	if !ok {
		return
	}
	if reason != "" {
		writeError(w, http.StatusConflict, reason)
		return
	}
	disk := r.PathValue("disk")
	if body.Confirm != disk || body.Fingerprint == "" {
		writeError(w, http.StatusBadRequest, "type the disk name as confirm and send the fingerprint from the preview")
		return
	}
	if !rt.requireHubStepUp(w, r, hostStepUpID, true, "erases a disk") {
		return
	}
	// A started format must finish even if the browser goes away.
	p, err := h.Apply(context.WithoutCancel(r.Context()), disk, rt.diskMountBase(r.Context()), body.Fingerprint)
	if err != nil {
		rt.logger.Warn("api: node disks: format failed", slog.String("disk", disk), slog.String("error", err.Error()))
		rt.writeDiskError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}
