package api

import (
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

// Tenants may read it: the handler shares the scope path of the log search.
func init() {
	// ref: 68ad0a2f4b8a
	tenantRoutes["GET /api/v1/logs/volume"] = true
}

type logVolumeBucketResource struct {
	Start  time.Time      `json:"start"`
	Total  int            `json:"total"`
	Levels map[string]int `json:"levels"`
}

type logVolumeResponse struct {
	From          time.Time                 `json:"from"`
	To            time.Time                 `json:"to"`
	BucketSeconds int                       `json:"bucket_seconds"`
	Total         int                       `json:"total"`
	AppsSearched  int                       `json:"apps_searched"`
	AppsSkipped   int                       `json:"apps_skipped"`
	Buckets       []logVolumeBucketResource `json:"buckets"`
}

// handleLogVolume counts matching log lines per time bucket and level, with the
// same filters and app scope as the cross-app search.
func (rt *Router) handleLogVolume(w http.ResponseWriter, r *http.Request) {
	lim := rt.runtimeSettings.LogSearchAllLimits(r.Context())
	from, to, err := parseTimeRange(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// The window is bounded before the buckets are laid out.
	if to.Sub(from) > lim.MaxWindow {
		writeError(w, http.StatusBadRequest, "time range exceeds the cross-app search window of "+lim.MaxWindow.String())
		return
	}
	vol := telemetry.NewLogVolume(from, to, rt.runtimeSettings.LogVolumeMaxBuckets(r.Context()))
	found, ok := rt.collectAllLogs(w, r, "log volume", lim, lim.MaxRows, vol.Add)
	if !ok {
		return
	}
	resp := logVolumeResponse{From: from, To: to, BucketSeconds: int(vol.Step / time.Second), AppsSearched: found.appsSearched, AppsSkipped: found.appsSkipped, Buckets: make([]logVolumeBucketResource, 0, len(vol.Buckets))}
	for _, b := range vol.Buckets {
		resp.Total += b.Total
		resp.Buckets = append(resp.Buckets, logVolumeBucketResource{Start: b.Start, Total: b.Total, Levels: b.Levels})
	}
	writeJSON(w, http.StatusOK, resp)
}
