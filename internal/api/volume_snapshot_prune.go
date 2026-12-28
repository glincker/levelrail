package api

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/glincker/levelrail/internal/fssnapshot"
)

type volumeSnapshotPruner interface {
	PlanPrune(ctx context.Context, t fssnapshot.Target, keep int) (fssnapshot.PrunePlan, error)
	Prune(ctx context.Context, t fssnapshot.Target, keep int, agreed fssnapshot.PrunePlan) error
}

// prunerFor writes its own error on false.
func (rt *Router) prunerFor(w http.ResponseWriter, r *http.Request, keep int) (volumeSnapshotPruner, fssnapshot.Target, bool) {
	// ref: edb46785248b
	if keep < 1 {
		writeError(w, http.StatusBadRequest, "keep must be 1 or more")
		return nil, fssnapshot.Target{}, false
	}
	tool, target, err := rt.snapshotTarget(r.Context(), r.PathValue("name"))
	if err != nil {
		rt.writeFSSnapshotError(w, err)
		return nil, target, false
	}
	pruner, ok := tool.(volumeSnapshotPruner)
	if !ok {
		writeError(w, http.StatusNotImplemented, "snapshot cleanup is not available")
		return nil, target, false
	}
	return pruner, target, true
}

func (rt *Router) handlePreviewVolumePrune(w http.ResponseWriter, r *http.Request) {
	keep, _ := strconv.Atoi(r.URL.Query().Get("keep"))
	pruner, target, ok := rt.prunerFor(w, r, keep)
	if !ok {
		return
	}
	plan, err := pruner.PlanPrune(r.Context(), target, keep)
	if err != nil {
		rt.writeFSSnapshotError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (rt *Router) handleVolumePrune(w http.ResponseWriter, r *http.Request) {
	body, ok := decodeJSON[struct {
		Keep    int    `json:"keep"`
		Confirm string `json:"confirm"`
		// Snapshots and Replaced repeat the preview.
		Snapshots []string `json:"snapshots"`
		Replaced  []string `json:"replaced"`
	}](w, r, maxSnapshotBody)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if body.Confirm != name {
		writeError(w, http.StatusBadRequest, "type the volume name as confirm")
		return
	}
	pruner, target, ok := rt.prunerFor(w, r, body.Keep)
	if !ok {
		return
	}
	agreed := fssnapshot.PrunePlan{Snapshots: body.Snapshots, Replaced: body.Replaced}
	if err := pruner.Prune(context.WithoutCancel(r.Context()), target, body.Keep, agreed); err != nil {
		rt.logger.Warn("api: volume snapshot cleanup failed", slog.String("volume", name), slog.String("error", err.Error()))
		rt.writeFSSnapshotError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, agreed)
}
