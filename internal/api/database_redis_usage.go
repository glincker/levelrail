package api

import (
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/dbparams"
	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/redisusage"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const redisUsageBatch = 100

// redisUsageResponse is the body of GET /api/v1/databases/{name}/redis/usage.
type redisUsageResponse struct {
	Database  string `json:"database"`
	Engine    string `json:"engine"`
	CheckedAt string `json:"checked_at"`
	// CanFix is true when the policy can be changed through the database's params.
	CanFix bool `json:"can_fix"`
	redisusage.Report
}

// handleGetRedisUsage does a capped, sampled memory report of a Redis family database.
func (rt *Router) handleGetRedisUsage(w http.ResponseWriter, r *http.Request) {
	// ref: 3c6272cf4dc3
	target, desired, ok := rt.viewerTarget(w, r, true)
	if !ok {
		return
	}
	ctx := r.Context()
	report, err := redisusage.Collect(ctx, target, redisusage.Options{
		MaxKeys: rt.runtimeSettings.Limit(ctx, runtimesettings.KeyRedisUsageMaxKeys),
		Timeout: time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyRedisUsageTimeout)) * time.Second,
		Top:     rt.runtimeSettings.Limit(ctx, runtimesettings.KeyRedisUsageTop),
		Batch:   max(1, min(redisUsageBatch, target.Limits.MaxRows)),
	}, dbviewer.ErrTimeout)
	if err != nil {
		rt.writeViewerError(w, "api: redis usage failed", desired.Name, err)
		return
	}
	_, canFix := dbparams.FamilyFor(desired.Engine)
	writeJSON(w, http.StatusOK, redisUsageResponse{
		Database: desired.Name, Engine: desired.Engine, CheckedAt: time.Now().UTC().Format(time.RFC3339),
		CanFix: canFix, Report: report,
	})
}
