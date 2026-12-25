package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/glincker/levelrail/internal/store"
)

const (
	protectActionSchedule = "schedule"
	protectActionDrill    = "drill"

	protectGapNoTarget       = "no_target"
	protectGapNoOffBoxTarget = "no_off_box_target"
)

type backupProtectItem struct {
	Action  string `json:"action"`
	Kind    string `json:"kind"`
	AppName string `json:"app_name,omitempty"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	// BackupID is the backup a drill restores.
	BackupID   string `json:"backup_id,omitempty"`
	DrillID    string `json:"drill_id,omitempty"`
	ApprovalID string `json:"approval_id,omitempty"`
	// Recipe is offered with a new volume schedule and applied only when the caller names its fingerprint.
	Recipe           *backupRecipeResource `json:"recipe,omitempty"`
	RecipeStatus     string                `json:"recipe_status,omitempty"`
	RecipeReason     string                `json:"recipe_reason,omitempty"`
	RecipeApprovalID string                `json:"recipe_approval_id,omitempty"`
}

// backupProtectGap is something the plan cannot fix; Kind and Name are empty for an install wide gap.
type backupProtectGap struct {
	Kind    string `json:"kind,omitempty"`
	AppName string `json:"app_name,omitempty"`
	Name    string `json:"name,omitempty"`
	Code    string `json:"code"`
	Text    string `json:"text"`
}

type backupProtectReport struct {
	Applied    bool                   `json:"applied"`
	Target     *templateProtectTarget `json:"target,omitempty"`
	Schedule   string                 `json:"schedule"`
	Retain     int                    `json:"retain"`
	RetainDays int                    `json:"retain_days"`
	Items      []backupProtectItem    `json:"items"`
	Gaps       []backupProtectGap     `json:"gaps"`
	Notes      []string               `json:"notes"`
}

// readinessProtectItems turns one readiness row into the requests that would improve it and the reasons none can.
func readinessProtectItems(row readinessRow) ([]backupProtectItem, []backupProtectGap) {
	// ref: 84e24dde357b
	var items []backupProtectItem
	var gaps []backupProtectGap
	for _, reason := range row.Reasons {
		it := backupProtectItem{Kind: row.Kind, AppName: row.AppName, Name: row.Name}
		switch {
		case reason.Code == "no_schedule":
			it.Action = protectActionSchedule
		case (reason.Code == "never_verified" || reason.Code == "verify_stale") && row.latestBackupID != "":
			it.Action, it.BackupID = protectActionDrill, row.latestBackupID
		default:
			gaps = append(gaps, backupProtectGap{Kind: row.Kind, AppName: row.AppName, Name: row.Name, Code: reason.Code, Text: reason.Text})
			continue
		}
		items = append(items, it)
	}
	return items, gaps
}

// buildProtectReport plans from the caller's own readiness view; nothing is changed.
func (rt *Router) buildProtectReport(r *http.Request, p templateProtectRequest, only []protectPlanItem) (backupProtectReport, error) {
	readiness, err := rt.buildReadiness(r)
	if err != nil {
		return backupProtectReport{}, err
	}
	rep := backupProtectReport{Schedule: p.Schedule, Retain: p.Retain, RetainDays: p.RetainDays, Items: []backupProtectItem{}, Gaps: []backupProtectGap{}, Notes: []string{
		"a drill item starts one restore drill now; recurring drills run automatically for every backed up resource",
		"an approval policy can still hold an item when it is applied",
	}}
	target, targetGap := rt.resolveProtectTarget(r, p.TargetID)
	rep.Target = target
	switch {
	case target == nil:
		rep.Gaps = append(rep.Gaps, backupProtectGap{Code: protectGapNoTarget, Text: targetGap})
	case target.Location != protectLocationRemote:
		rep.Gaps = append(rep.Gaps, backupProtectGap{Code: protectGapNoOffBoxTarget, Text: target.Warning})
	}
	wanted := make(map[protectPlanItem]bool, len(only))
	for _, o := range only {
		o.Scratch = false
		wanted[o] = true
	}
	for _, row := range readiness.Resources {
		if len(wanted) > 0 && !wanted[protectPlanItem{Kind: row.Kind, AppName: row.AppName, Name: row.Name}] {
			continue
		}
		items, gaps := readinessProtectItems(row)
		rep.Items, rep.Gaps = append(rep.Items, items...), append(rep.Gaps, gaps...)
	}
	allowed, err := rt.authorizeRefPredicate(r, AbilityWriteSensitive)
	if err != nil {
		return rep, fmt.Errorf("authorize: %w", err)
	}
	for i := range rep.Items {
		it := &rep.Items[i]
		ref, req := protectItemCall(*it)
		reason, err := rt.predictCallDenial(r, allowed, ref, "this needs the "+AbilityWriteSensitive+" ability on this resource", req)
		if err != nil {
			return rep, fmt.Errorf("authorize: %w", err)
		}
		switch {
		case reason != "":
			it.Status, it.Reason = protectStatusDenied, reason
		case it.Action == protectActionSchedule && target == nil:
			it.Status, it.Reason = protectStatusGap, targetGap
		default:
			it.Status = protectStatusPlanned
		}
		if it.Status == protectStatusPlanned && it.Action == protectActionSchedule && it.Kind == store.BackupResourceKindVolume {
			rec, _, err := rt.loadVolumeRecipe(r, it.AppName, it.Name)
			if err != nil {
				return rep, err
			}
			if rec != nil && rec.State == recipeStateAvailable {
				it.Recipe = rec
			}
		}
	}
	return rep, nil
}

// protectItemCall is the REST request one item stands for, the same one a caller could send directly.
func protectItemCall(it backupProtectItem) (resourceRef, agentRequest) {
	ref, kind, name := appRef(it.AppName), "app", it.AppName
	path := "/api/v1/apps/" + url.PathEscape(it.AppName) + "/volumes/" + url.PathEscape(it.Name) + "/backup-schedule"
	pattern := "PUT /api/v1/apps/{name}/volumes/{volume}/backup-schedule"
	if it.Kind == store.BackupResourceKindDatabase {
		ref, kind, name = databaseRef(it.Name), "database", it.Name
		path = "/api/v1/databases/" + url.PathEscape(it.Name) + "/backup-schedule"
		pattern = "PUT /api/v1/databases/{name}/backup-schedule"
	}
	req := agentRequest{Ability: AbilityWriteSensitive, Method: http.MethodPut, Path: path, Pattern: pattern, ResourceKind: kind, ResourceName: name}
	if it.Action == protectActionDrill {
		req = agentRequest{Ability: AbilityWriteSensitive, Method: http.MethodPost, Path: "/api/v1/backups/drills", Pattern: "POST /api/v1/backups/drills"}
	}
	return ref, req
}

// handlePlanBackupProtect handles GET /api/v1/backups/protect/plan: what would fix the resources that are not ready.
func (rt *Router) handlePlanBackupProtect(w http.ResponseWriter, r *http.Request) {
	if rt.backupProtection == nil {
		writeError(w, http.StatusNotImplemented, "backup coverage is not configured on this control plane")
		return
	}
	q := r.URL.Query()
	p := templateProtectRequest{TargetID: q.Get("target_id"), Schedule: q.Get("schedule")}
	for key, dst := range map[string]*int{"retain": &p.Retain, "retain_days": &p.RetainDays} {
		if v := q.Get(key); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				writeError(w, http.StatusBadRequest, key+" must be a number")
				return
			}
			*dst = n
		}
	}
	p, err := normalizeProtectRequest(p)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rep, err := rt.buildProtectReport(r, p, nil)
	if err != nil {
		rt.internalError(w, "api: backup protect plan failed", err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}
