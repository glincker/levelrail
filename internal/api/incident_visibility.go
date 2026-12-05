package api

import (
	"errors"
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/incident"
	"github.com/glincker/levelrail/internal/store"
)

// incidentReadable limits alert incidents to callers who could read the alert itself: the app's
// readers, or platform alert readers when no single app is named.
func (rt *Router) incidentReadable(r *http.Request, sight incidentSight, inc store.InternalStatusIncident) bool {
	// ref: e7444f6d35ae
	if inc.Source != incidentSourceAlert || sight.apps == nil {
		return true
	}
	ruleID, app, auto := incident.ParseAlertRef(inc.SourceRef)
	if !auto && rt.alertRules != nil {
		if rule, err := rt.alertRules.GetRule(r.Context(), ruleID); err == nil && rule != nil {
			app = rule.App()
		}
	}
	if app == "" {
		return sight.platformAlerts
	}
	return slices.Contains(sight.apps, app)
}

// requireIncidentSight answers 404 on every by id route for an alert incident the caller cannot read.
func (rt *Router) requireIncidentSight(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if rt.incidents == nil {
			next(w, r)
			return
		}
		inc, err := rt.incidents.GetInternalStatusIncident(r.Context(), r.PathValue("id"))
		if errors.Is(err, store.ErrStatusIncidentNotFound) {
			next(w, r)
			return
		}
		if err != nil {
			rt.internalError(w, "api: incident visibility: load failed", err)
			return
		}
		sight, err := rt.incidentSight(r)
		if err != nil {
			rt.internalError(w, "api: incident visibility failed", err)
			return
		}
		if !rt.incidentReadable(r, sight, inc) {
			writeError(w, http.StatusNotFound, "incident not found")
			return
		}
		next(w, r)
	}
}
