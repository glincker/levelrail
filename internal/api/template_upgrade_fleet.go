package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/templateupgrade"
)

const (
	auditActionTemplateUpgradeBulk = "template_upgrade.bulk"

	bulkStatusPlan   = "planned"
	bulkStatusStart  = "started"
	bulkStatusSkip   = "skipped"
	bulkStatusRefuse = "refused"
)

// templateUpgradeFleetItem is one template app that has a newer catalog entry. It carries image
// tags and risk only, never env values.
type templateUpgradeFleetItem struct {
	AppID        string               `json:"app_id"`
	TemplateID   string               `json:"template_id"`
	FromVersion  string               `json:"from_version"`
	ToVersion    string               `json:"to_version"`
	Risk         templateupgrade.Risk `json:"risk"`
	Automatic    bool                 `json:"automatic"`
	BulkEligible bool                 `json:"bulk_eligible"`
}

// bulkEligible is the one rule for a bulk upgrade: the planner calls it low risk and automatic.
func bulkEligible(p templateupgrade.Plan) bool {
	return p.HasChanges && p.Automatic && p.Risk == templateupgrade.RiskLow && len(p.Blockers) == 0
}

// templateUpgradeFleet plans every template app the predicate allows and keeps those with an
// actionable, unblocked upgrade. An app whose plan cannot be built is left out.
func (rt *Router) templateUpgradeFleet(r *http.Request, allowed func(resourceRef) (bool, error)) ([]templateUpgradeFleetItem, error) {
	revs := rt.composeRevisionStore()
	if revs == nil {
		return nil, nil
	}
	ids, err := revs.ListComposeApps(r.Context())
	if err != nil {
		return nil, err
	}
	sort.Strings(ids)
	out := []templateUpgradeFleetItem{}
	for _, id := range ids {
		ok, err := allowed(appRef(id))
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		st, e := rt.loadTemplateUpgrade(r, id)
		if e != nil || !st.plan.HasChanges || len(st.plan.Blockers) > 0 {
			continue
		}
		p := st.plan
		out = append(out, templateUpgradeFleetItem{
			AppID: id, TemplateID: p.TemplateID, FromVersion: p.FromVersion, ToVersion: p.ToVersion,
			Risk: p.Risk, Automatic: p.Automatic, BulkEligible: bulkEligible(p),
		})
	}
	return out, nil
}

// handleListTemplateUpgrades handles GET /api/v1/template-upgrades: the fleet view of apps that
// can move to a newer catalog entry, plus the latest upgrade run per app. Apps the caller cannot read are left out.
func (rt *Router) handleListTemplateUpgrades(w http.ResponseWriter, r *http.Request) {
	allowed, err := rt.authorizeRefPredicate(r, AbilityRead)
	if err != nil {
		rt.internalError(w, "api: template upgrades: authorize", err)
		return
	}
	items, err := rt.templateUpgradeFleet(r, allowed)
	if err != nil {
		rt.internalError(w, "api: template upgrades: list failed", err)
		return
	}
	runs, err := rt.recentTemplateUpgradeRuns(r.Context(), allowed)
	if err != nil {
		rt.internalError(w, "api: template upgrades: list runs failed", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"apps": items, "recent_runs": runs,
		"bulk_max_apps": rt.bulkLimit(r.Context(), runtimesettings.KeyTemplateBulkUpgradeMaxApps),
	})
}

type templateUpgradeBulkRequest struct {
	// Apps narrows the run; empty means every eligible app the caller may deploy.
	Apps []string `json:"apps,omitempty"`
	// DryRun defaults to true: nothing starts unless it is explicitly false.
	DryRun       *bool  `json:"dry_run,omitempty"`
	ConfirmToken string `json:"confirm_token,omitempty"`
}

type templateUpgradeBulkResult struct {
	AppID       string               `json:"app_id"`
	FromVersion string               `json:"from_version,omitempty"`
	ToVersion   string               `json:"to_version,omitempty"`
	Risk        templateupgrade.Risk `json:"risk,omitempty"`
	Status      string               `json:"status"`
	Code        string               `json:"code,omitempty"`
	Message     string               `json:"message,omitempty"`
}

type templateUpgradeBulkResponse struct {
	DryRun       bool                        `json:"dry_run"`
	ConfirmToken string                      `json:"confirm_token,omitempty"`
	MaxApps      int                         `json:"max_apps"`
	Results      []templateUpgradeBulkResult `json:"results"`
}

// bulkConfirmToken binds a confirmation to the exact versions a dry run showed, so a catalog or
// app change between the preview and the apply forces a new look.
func bulkConfirmToken(items []templateUpgradeFleetItem) string {
	lines := make([]string, 0, len(items))
	for _, it := range items {
		lines = append(lines, it.AppID+"|"+it.FromVersion+"|"+it.ToVersion)
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:16])
}

// capturedError reads the error and code a gate or handler wrote to a captureWriter.
func capturedError(cw *captureWriter) (code, msg string) {
	var body struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	_ = json.Unmarshal(cw.body.Bytes(), &body)
	if body.Error == "" {
		body.Error = strings.TrimSpace(cw.body.String())
	}
	return body.Code, body.Error
}

// handleBulkTemplateUpgrade handles POST /api/v1/template-upgrades/bulk. It only touches apps the
// planner calls low risk and the caller may deploy, previews by default, and starts each app
// through the same per-app path (gates, backup check, watch and rollback).
func (rt *Router) handleBulkTemplateUpgrade(w http.ResponseWriter, r *http.Request) {
	var req templateUpgradeBulkRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	dryRun := req.DryRun == nil || *req.DryRun
	maxApps := rt.bulkLimit(r.Context(), runtimesettings.KeyTemplateBulkUpgradeMaxApps)
	if !dryRun && rt.emergencyLockedNow(r.Context()) {
		writeCodedError(w, http.StatusLocked, errCodeEmergencyLocked, "deploys are locked by an emergency lock; a root user lifts it with the emergency unlock")
		return
	}
	allowed, err := rt.authorizeRefPredicate(r, AbilityDeploy)
	if err != nil {
		rt.internalError(w, "api: template upgrades bulk: authorize", err)
		return
	}
	fleet, err := rt.templateUpgradeFleet(r, allowed)
	if err != nil {
		rt.internalError(w, "api: template upgrades bulk: list failed", err)
		return
	}
	want := map[string]bool{}
	for _, a := range req.Apps {
		want[strings.TrimSpace(a)] = true
	}
	resp := templateUpgradeBulkResponse{DryRun: dryRun, MaxApps: maxApps, Results: []templateUpgradeBulkResult{}}
	var eligible []templateUpgradeFleetItem
	seen := map[string]bool{}
	for _, it := range fleet {
		if len(want) > 0 && !want[it.AppID] {
			continue
		}
		seen[it.AppID] = true
		if !it.BulkEligible {
			resp.Results = append(resp.Results, templateUpgradeBulkResult{AppID: it.AppID, FromVersion: it.FromVersion, ToVersion: it.ToVersion, Risk: it.Risk, Status: bulkStatusSkip, Message: "not low risk: upgrade this app on its own"})
			continue
		}
		eligible = append(eligible, it)
	}
	// An unknown, unreadable or not upgradable name answers the same, so the list leaks nothing.
	for _, a := range req.Apps {
		if a = strings.TrimSpace(a); !seen[a] {
			seen[a] = true
			resp.Results = append(resp.Results, templateUpgradeBulkResult{AppID: a, Status: bulkStatusSkip, Message: "no upgrade available for this app"})
		}
	}
	if len(eligible) > maxApps {
		writeCodedError(w, http.StatusBadRequest, errCodeBulkTooManyApps, fmt.Sprintf("%d apps selected, the limit is %d: narrow the request with apps", len(eligible), maxApps))
		return
	}
	token := bulkConfirmToken(eligible)
	if dryRun {
		resp.ConfirmToken = token
	} else if req.ConfirmToken != token {
		writeCodedError(w, http.StatusConflict, errCodeBulkConfirmRequired, "confirm_token does not match the current plan: run a dry run and pass its confirm_token")
		return
	}
	for _, it := range eligible {
		res := templateUpgradeBulkResult{AppID: it.AppID, FromVersion: it.FromVersion, ToVersion: it.ToVersion, Risk: it.Risk}
		if dryRun {
			res.Status = bulkStatusPlan
			if code, msg := rt.dryRunTemplateGate(r, it.AppID); msg != "" {
				res.Status, res.Code, res.Message = bulkStatusRefuse, code, msg
			}
		} else {
			res.Status, res.Code, res.Message = rt.startBulkTemplateUpgrade(r, it.AppID)
			rt.auditTemplateUpgradeBulk(r, it, res)
		}
		resp.Results = append(resp.Results, res)
	}
	writeJSON(w, http.StatusOK, resp)
}

// dryRunTemplateGate reports what the gates would say now, without starting anything.
func (rt *Router) dryRunTemplateGate(r *http.Request, appID string) (code, msg string) {
	st, e := rt.loadTemplateUpgrade(r, appID)
	if e != nil {
		return "", e.msg
	}
	cw := &captureWriter{header: http.Header{}}
	if rt.templateUpgradeGate(cw, r, st) {
		return "", ""
	}
	return capturedError(cw)
}

// startBulkTemplateUpgrade runs one app through the per-app apply handler with no risk or
// capability acceptance, so anything beyond a plain low risk upgrade is refused there.
func (rt *Router) startBulkTemplateUpgrade(r *http.Request, appID string) (status, code, msg string) {
	sub := httptest.NewRequestWithContext(r.Context(), http.MethodPost, "/api/v1/apps/"+url.PathEscape(appID)+"/template-upgrade", strings.NewReader("{}"))
	sub.SetPathValue("name", appID)
	sub.RemoteAddr = r.RemoteAddr
	sub.Header = r.Header.Clone()
	cw := &captureWriter{header: http.Header{}}
	rt.handleApplyTemplateUpgrade(cw, sub)
	if cw.status == http.StatusAccepted {
		return bulkStatusStart, "", ""
	}
	code, msg = capturedError(cw)
	return bulkStatusRefuse, code, msg
}

// templateUpgradeGate applies the deploy gates the compose path itself does not: the emergency
// lock, app protection, the app and member freeze windows and the deploy policy for each new
// image. ok false means a response was written.
func (rt *Router) templateUpgradeGate(w http.ResponseWriter, r *http.Request, st templateUpgradeState) bool {
	appID := st.plan.AppID
	if rt.emergencyLockedNow(r.Context()) {
		writeCodedError(w, http.StatusLocked, errCodeEmergencyLocked, "deploys are locked by an emergency lock; a root user lifts it with the emergency unlock")
		return false
	}
	if _, ok := rt.freezeGate(w, r, appID, freezeOverride{}); !ok {
		return false
	}
	if rt.deploySafety != nil {
		if s := rt.composeMemberFreeze(r.Context(), appID, deploy.FreezeStatus{}); s.Frozen {
			writeError(w, http.StatusLocked, (&deploy.FrozenError{Status: s}).Error())
			return false
		}
	}
	services, err := rt.appGroups.ListServicesByApp(r.Context(), appID)
	if err != nil {
		rt.internalError(w, "api: template upgrade: list services for policy failed", err, slog.String("app", appID))
		return false
	}
	newImage := map[string]string{}
	for _, sp := range st.plan.Services {
		if sp.Image != nil && !sp.Image.Preserved && sp.Image.To != "" {
			newImage[appID+"-"+sp.Name] = sp.Image.To
		}
	}
	for _, svc := range services {
		img, ok := newImage[svc.Name]
		if !ok {
			continue
		}
		candidate := svc
		candidate.Image = img
		if _, ok := rt.policyGate(w, r, candidate, policyOverride{}); !ok {
			return false
		}
	}
	return true
}

// auditTemplateUpgradeBulk writes one audit row per app the bulk apply touched.
func (rt *Router) auditTemplateUpgradeBulk(r *http.Request, it templateUpgradeFleetItem, res templateUpgradeBulkResult) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: template upgrade bulk audit id failed", slog.String("error", err.Error()))
		return
	}
	detail, _ := json.Marshal(map[string]string{"app": it.AppID, "template": it.TemplateID, "from": it.FromVersion, "to": it.ToVersion, "outcome": res.Status, "code": res.Code})
	a := rt.accessActor(r)
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityDeploy, Method: http.MethodPost, Path: "/api/v1/apps/" + it.AppID + "/template-upgrade#bulk",
		StatusCode: http.StatusOK, RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")), Action: auditActionTemplateUpgradeBulk, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: template upgrade bulk audit save failed", slog.String("error", err.Error()), slog.String("app", it.AppID))
	}
}
