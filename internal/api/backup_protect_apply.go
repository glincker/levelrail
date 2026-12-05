package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

type backupProtectRequest struct {
	templateProtectRequest
	// Only narrows the plan to these resources.
	Only []protectPlanItem `json:"only,omitempty"`
}

// handleApplyBackupProtect handles POST /api/v1/backups/protect. The plan is recomputed, and each item
// is sent as the caller's own request, so nothing here grants more than a direct call would.
func (rt *Router) handleApplyBackupProtect(w http.ResponseWriter, r *http.Request) {
	// ref: 343e9572f66a
	if rt.backupProtection == nil {
		writeError(w, http.StatusNotImplemented, "backup coverage is not configured on this control plane")
		return
	}
	var req backupProtectRequest
	if !decodeReq(w, r, &req) {
		return
	}
	p, err := normalizeProtectRequest(req.templateProtectRequest)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rep, err := rt.buildProtectReport(r, p, req.Only)
	if err != nil {
		rt.internalError(w, "api: backup protect: plan failed", err)
		return
	}
	rep.Applied = true
	counts := map[string]int{}
	for i := range rep.Items {
		it := &rep.Items[i]
		// Predicted denials are still sent, so the real route decides and audits them.
		if it.Status != protectStatusGap {
			rt.applyProtectItem(r, it, rep.Target, p)
		}
		counts[it.Status]++
	}
	rt.logger.Info("api: backup protect applied", slog.Int("items", len(rep.Items)), slog.Int("created", counts[protectStatusCreated]), slog.Int("denied", counts[protectStatusDenied]), slog.Int("failed", counts[protectStatusFailed]))
	writeJSON(w, http.StatusOK, rep)
}

// applyProtectItem sends one item's request; its outcome never undoes or stops the others.
func (rt *Router) applyProtectItem(r *http.Request, it *backupProtectItem, target *templateProtectTarget, p templateProtectRequest) {
	_, call := protectItemCall(*it)
	var body any = startDrillRequest{BackupID: it.BackupID}
	if it.Action == protectActionSchedule {
		body = setVolumeBackupScheduleRequest{TargetID: target.ID, Schedule: p.Schedule, Retain: p.Retain, RetainDays: p.RetainDays}
	}
	code, raw, err := rt.callAsCaller(r, call.Method, call.Path, body)
	if err != nil {
		rt.logger.Error("api: backup protect: call failed", slog.String("path", call.Path), slog.String("error", err.Error()))
		it.Status, it.Reason = protectStatusFailed, "could not send this request"
		return
	}
	if it.Action == protectActionDrill && code == http.StatusAccepted {
		if id := startedDrillID(raw); id != "" {
			it.Status, it.Reason, it.DrillID = protectStatusCreated, "", id
			return
		}
	}
	it.Status, it.Reason, it.ApprovalID = protectOutcome(code, raw)
}

// startedDrillID tells a started drill apart from a 202 that holds the call for approval.
func startedDrillID(body []byte) string {
	var started struct {
		ID       string `json:"id"`
		BackupID string `json:"backup_id"`
	}
	if err := json.Unmarshal(body, &started); err != nil || started.BackupID == "" {
		return ""
	}
	return started.ID
}
