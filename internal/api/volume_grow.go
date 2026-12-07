package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

// volumeGrowRequest asks whether a volume can reach Size. Docker volumes carry no quota,
// so the answer is a disk check, never a resize.
type volumeGrowRequest struct {
	Size   string `json:"size"`
	DryRun bool   `json:"dry_run"`
}

type volumeGrowResource struct {
	App             string `json:"app"`
	Volume          string `json:"volume"`
	NodeID          string `json:"node_id,omitempty"`
	TargetBytes     int64  `json:"target_bytes"`
	UsedBytes       *int64 `json:"used_bytes,omitempty"`
	NodeFreeBytes   *int64 `json:"node_free_bytes,omitempty"`
	GrowthBytes     int64  `json:"growth_bytes"`
	CanGrow         bool   `json:"can_grow"`
	Applied         bool   `json:"applied"`
	Reason          string `json:"reason,omitempty"`
	Note            string `json:"note"`
	TransferPointer string `json:"transfer_pointer"`
}

const (
	volumeGrowNote     = "Docker named volumes have no size limit, so there is nothing to raise. This check only compares the requested size with the free disk of the node holding the volume."
	volumeGrowTransfer = "To move the data to a bigger disk, export the volume and import it on the target node (volumes export and volumes import)."
)

// decideVolumeGrow is the pure check: used or free of -1 means unknown.
func decideVolumeGrow(used, target, free int64) (growth int64, ok bool, reason string) {
	// ref: 5b81b4c6aff4
	growth = target
	if used >= 0 {
		if target < used {
			return 0, false, "the requested size is smaller than the data already in the volume"
		}
		growth = target - used
	}
	if free < 0 {
		return growth, false, "the free disk of the node is unknown, so growth cannot be confirmed"
	}
	if growth > free {
		return growth, false, "the node does not have enough free disk for this growth"
	}
	return growth, true, ""
}

// parseVolumeSize reads "20G", "512MiB" or plain bytes as binary multiples.
func parseVolumeSize(s string) (int64, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimSuffix(strings.TrimSuffix(s, "b"), "i")
	mult := int64(1)
	for suffix, m := range map[string]int64{"k": 1 << 10, "m": 1 << 20, "g": 1 << 30, "t": 1 << 40} {
		if strings.HasSuffix(s, suffix) {
			mult, s = m, strings.TrimSuffix(s, suffix)
			break
		}
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || n <= 0 || n*float64(mult) > float64(1<<62) {
		return 0, errors.New("size must be a positive amount such as 20G or 512M")
	}
	return int64(n * float64(mult)), nil
}

// handleVolumeGrowCheck checks whether a volume could reach a requested size given the free disk
// of its node, and changes nothing. POST /api/v1/apps/{name}/volumes/{volume}/growth-check.
func (rt *Router) handleVolumeGrowCheck(w http.ResponseWriter, r *http.Request) {
	app, vol := r.PathValue("name"), r.PathValue("volume")
	if _, ok := rt.loadServiceVolume(w, r, app, vol, "api: volume grow: load service failed"); !ok {
		return
	}
	var req volumeGrowRequest
	if !decodeReq(w, r, &req) {
		return
	}
	target, err := parseVolumeSize(req.Size)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), app)
	if err != nil {
		if errors.Is(err, store.ErrServiceNotFound) {
			writeError(w, http.StatusNotFound, "app not found")
			return
		}
		rt.internalError(w, "api: volume grow: load app failed", err, slog.String("name", app))
		return
	}
	used, free := int64(-1), int64(-1)
	if rt.telemetry != nil {
		now := time.Now().UTC()
		samples, serr := alerting.VolumeSizeHistory(r.Context(), rt.telemetry, app+"/"+vol, now.Add(-24*time.Hour), now)
		if serr == nil && len(samples) > 0 {
			used = int64(samples[len(samples)-1].Value)
		}
	}
	if c := rt.nodeCapacity(svc.NodeID); c.DiskFreeBytes.Known {
		free = c.DiskFreeBytes.Value
	}
	growth, ok, reason := decideVolumeGrow(used, target, free)
	res := volumeGrowResource{
		App: app, Volume: vol, NodeID: svc.NodeID, TargetBytes: target, GrowthBytes: growth,
		CanGrow: ok, Reason: reason, Note: volumeGrowNote, TransferPointer: volumeGrowTransfer,
	}
	if used >= 0 {
		res.UsedBytes = &used
	}
	if free >= 0 {
		res.NodeFreeBytes = &free
	}
	writeJSON(w, http.StatusOK, res)
}
