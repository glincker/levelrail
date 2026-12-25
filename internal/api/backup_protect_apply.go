package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"slices"

	"github.com/glincker/levelrail/internal/store"
)

type backupProtectRequest struct {
	templateProtectRequest
	// Only narrows the plan to these resources.
	Only []protectPlanItem `json:"only,omitempty"`
	// Recipes are the backup recipes the caller reviewed and wants applied with the schedule.
	Recipes []backupProtectRecipe `json:"recipes,omitempty"`
}

// backupProtectRecipe names one reviewed recipe; the fingerprint proves which commands were shown.
type backupProtectRecipe struct {
	AppName     string `json:"app_name"`
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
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
			// First the recipe, so the first scheduled backup already follows it.
			rt.applyProtectRecipe(r, it, req.Recipes)
			rt.applyProtectItem(r, it, rep.Target, p)
		}
		counts[it.Status]++
	}
	rt.logger.Info("api: backup protect applied", slog.Int("items", len(rep.Items)), slog.Int("created", counts[protectStatusCreated]), slog.Int("denied", counts[protectStatusDenied]), slog.Int("failed", counts[protectStatusFailed]))
	writeJSON(w, http.StatusOK, rep)
}

// applyProtectRecipe saves a reviewed recipe through the caller's own backup-policy PUT. A refused
// recipe is reported and never stops the schedule: a plain backup beats none.
func (rt *Router) applyProtectRecipe(r *http.Request, it *backupProtectItem, asked []backupProtectRecipe) {
	if it.Action != protectActionSchedule || it.Kind != store.BackupResourceKindVolume {
		return
	}
	i := slices.IndexFunc(asked, func(a backupProtectRecipe) bool { return a.AppName == it.AppName && a.Name == it.Name })
	if i < 0 {
		return
	}
	rec, saved, err := rt.loadVolumeRecipe(r, it.AppName, it.Name)
	switch {
	case err != nil:
		rt.logger.Error("api: backup protect: load recipe failed", slog.String("app", it.AppName), slog.String("error", err.Error()))
		it.RecipeStatus, it.RecipeReason = protectStatusFailed, "could not read the current backup policy"
		return
	case rec == nil:
		it.RecipeStatus, it.RecipeReason = protectStatusFailed, "this volume has no backup recipe"
		return
	case rec.State == recipeStateNoAccess:
		it.RecipeStatus, it.RecipeReason = protectStatusDenied, "a backup recipe needs the "+AbilityWriteSensitive+" ability on this app"
		return
	case rec.Fingerprint != asked[i].Fingerprint:
		it.RecipeStatus, it.RecipeReason = protectStatusFailed, "the recipe or the backup policy changed since it was shown; review it again"
		return
	}
	path := "/api/v1/apps/" + url.PathEscape(it.AppName) + "/volumes/" + url.PathEscape(it.Name) + "/backup-policy"
	code, raw, err := rt.callAsCaller(r, http.MethodPut, path, volumeBackupPolicyResource{
		RetainDaily: saved.RetainDaily, RetainWeekly: saved.RetainWeekly, RetainMonthly: saved.RetainMonthly,
		PreHook: rec.Proposed.PreHook, PostHook: rec.Proposed.PostHook, Quiesce: rec.Proposed.Quiesce, Excludes: rec.Proposed.Excludes,
	})
	if err != nil {
		rt.logger.Error("api: backup protect: recipe call failed", slog.String("app", it.AppName), slog.String("error", err.Error()))
		it.RecipeStatus, it.RecipeReason = protectStatusFailed, "could not send this request"
		return
	}
	it.RecipeStatus, it.RecipeReason, it.RecipeApprovalID = protectOutcome(code, raw)
}

// applyProtectItem sends one item's request; its outcome never undoes or stops the others.
func (rt *Router) applyProtectItem(r *http.Request, it *backupProtectItem, target *templateProtectTarget, p templateProtectRequest) {
	// A denied item can reach here without a target; its denial already says why.
	if it.Action == protectActionSchedule && target == nil {
		return
	}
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
