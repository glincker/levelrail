package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/drift"
	"github.com/glincker/levelrail/internal/proxyroutes"
	"github.com/glincker/levelrail/internal/store"
)

func init() {
	// ref: bd01d69c77d1
	// Every finding is filtered by the caller's app access; fix routes keep their own gates.
	tenantRoutes["GET /api/v1/drift"] = true
}

type driftReport struct {
	Findings      []drift.Finding `json:"findings"`
	AppsChecked   int             `json:"apps_checked"`
	RoutesChecked int             `json:"routes_checked"`
}

// handleDrift handles GET /api/v1/drift[?app=]: pending runtime changes and
// proxy route differences for what the caller can read.
func (rt *Router) handleDrift(w http.ResponseWriter, r *http.Request) {
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: drift: visibility", err)
		return
	}
	services, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: drift: list services", err)
		return
	}
	only := r.URL.Query().Get("app")
	out := driftReport{}
	var found []drift.Finding
	for _, svc := range services {
		if store.IsCanaryService(svc.Name) || (only != "" && svc.Name != only) || !canSee(svc.Name) {
			continue
		}
		out.AppsChecked++
		found = append(found, rt.appRuntimeDrift(r.Context(), svc)...)
	}
	routes, checked := rt.routeDrift(r, only, canSee)
	out.RoutesChecked = checked
	out.Findings = drift.Finalize(append(found, routes...), core.Drifts())
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) appRuntimeDrift(ctx context.Context, svc store.DesiredService) []drift.Finding {
	res, err := rt.computePendingChanges(ctx, svc)
	if err != nil {
		rt.logger.Warn("api: drift: pending changes failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return []drift.Finding{drift.Unknown(drift.ResourceApp, svc.Name, svc.Name)}
	}
	pending := make([]drift.Pending, 0, len(res.Changes))
	for _, c := range rt.nameInheritedChanges(ctx, svc, res.Changes) {
		pending = append(pending, drift.Pending{Kind: c.Kind, Keys: c.Keys, Since: c.Since})
	}
	return drift.Runtime(svc.Name, pending)
}

// routeDrift compares the managed proxy directory with the plan. Error detail
// can name server paths, so only root callers get it.
func (rt *Router) routeDrift(r *http.Request, only string, canSee func(string) bool) ([]drift.Finding, int) {
	deps := rt.proxyIntegration
	if deps == nil || deps.syncer == nil {
		return nil, 0
	}
	plan, err := deps.syncer.Plan(r.Context())
	if err == nil && !plan.Settings.Enabled() {
		return nil, 0
	}
	if err != nil {
		rt.logger.Warn("api: drift: proxy plan failed", slog.String("error", err.Error()))
		return []drift.Finding{drift.Unknown(drift.ResourceDomain, "proxy routes", "")}, 0
	}
	root := rt.callerHasAbility(r, AbilityRoot)
	var out []drift.Finding
	checked := 0
	for _, it := range plan.Items {
		if (only != "" && it.App != only) || !canSee(it.App) {
			continue
		}
		checked++
		state, detail := plan.State(it)
		if !root || state != proxyroutes.StateError {
			detail = ""
		}
		if f, ok := drift.Route(it.Domain, it.App, state, detail); ok {
			out = append(out, f)
		}
	}
	return out, checked
}
