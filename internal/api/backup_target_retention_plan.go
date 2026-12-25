package api

import (
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/backup"
)

const storageRetentionMaxDays = 36500

type targetRetentionPlanRequest struct {
	Keep int `json:"keep"`
	Days int `json:"days"`
}

type targetRetentionPlanResponse struct {
	backup.StorageRetentionPlan
	// Versioning is what the last check saw: Enabled frees nothing until versions expire, Suspended may.
	Versioning string `json:"versioning"`
}

// handleTargetRetentionPlan previews what a retention rule would remove on this storage.
// Retention itself is changed on each schedule.
func (rt *Router) handleTargetRetentionPlan(w http.ResponseWriter, r *http.Request) {
	// ref: c8489b451c58
	target, records, ok := rt.storageCheckTarget(w, r)
	if !ok {
		return
	}
	var req targetRetentionPlanRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.Keep < 1 || req.Days < 0 || req.Days > storageRetentionMaxDays {
		writeError(w, http.StatusBadRequest, "keep must be at least 1 and days between 0 and 36500")
		return
	}
	rows, err := records.ListBackupObjectRows(r.Context())
	if err != nil {
		rt.internalError(w, "api: retention plan: list backups failed", err)
		return
	}
	policies, err := backup.VolumeRetentionPolicies(r.Context(), records, rows)
	if err != nil {
		rt.internalError(w, "api: retention plan: read volume policies failed", err)
		return
	}
	res := targetRetentionPlanResponse{StorageRetentionPlan: backup.PlanStorageRetention(rows, policies, target.ID, req.Keep, req.Days, time.Now())}
	if rep := rt.storageChecks.resource(target).Report; rep != nil {
		res.Versioning = rep.Versioning
	}
	writeJSON(w, http.StatusOK, res)
}
