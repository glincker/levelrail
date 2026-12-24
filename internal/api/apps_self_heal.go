package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type probeHistorySource interface {
	ProbeHistory(app string, limit int) []application.ProbeSample
}

// SetProbeHistory wires the reconciler's probe results.
func (rt *Router) SetProbeHistory(s probeHistorySource) { rt.probeHistory = s }

// appSelfHealResource is GET and PATCH /api/v1/apps/{name}/health/self-heal's body.
type appSelfHealResource struct {
	Name            string `json:"name"`
	Override        string `json:"override"`
	InstanceDefault bool   `json:"instance_default"`
	Enabled         bool   `json:"enabled"`
	Source          string `json:"source"`
}

type appSelfHealRequest struct {
	Override string `json:"override"`
}

type appProbesResource struct {
	Name    string                    `json:"name"`
	Limit   int                       `json:"limit"`
	Results []application.ProbeSample `json:"results"`
}

// keepSelfHeal stops a probe edit, which carries no self-heal fields, from dropping them.
func keepSelfHeal(next, prev *store.ServiceHealth) *store.ServiceHealth {
	// ref: d650cf09d6df
	if prev == nil || (!prev.SelfHealOff && !prev.SelfHealOn && prev.SelfHealOverride == "") {
		return next
	}
	out := store.ServiceHealth{}
	if next != nil {
		out = *next
	}
	if !out.SelfHealOff && !out.SelfHealOn {
		out.SelfHealOff, out.SelfHealOn = prev.SelfHealOff, prev.SelfHealOn
	}
	out.SelfHealOverride = prev.SelfHealOverride
	return &out
}

func (rt *Router) selfHealResource(r *http.Request, name string, h *store.ServiceHealth) appSelfHealResource {
	def := rt.runtimeSettings.Bool(r.Context(), runtimesettings.KeyHealthSelfHeal)
	enabled, source := store.ResolveSelfHeal(h, def)
	override := store.SelfHealInherit
	if h != nil && h.SelfHealOverride != "" {
		override = h.SelfHealOverride
	}
	return appSelfHealResource{Name: name, Override: override, InstanceDefault: def, Enabled: enabled, Source: source}
}

func (rt *Router) loadSelfHealApp(w http.ResponseWriter, r *http.Request) (*store.DesiredService, bool) {
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: self-heal: load app failed", err, slog.String("name", name))
		return nil, false
	}
	return svc, true
}

// handleGetAppSelfHeal returns an app's self-heal override and what it resolves to.
func (rt *Router) handleGetAppSelfHeal(w http.ResponseWriter, r *http.Request) {
	if svc, ok := rt.loadSelfHealApp(w, r); ok {
		writeJSON(w, http.StatusOK, rt.selfHealResource(r, r.PathValue("name"), svc.Health))
	}
}

// handlePatchAppSelfHeal sets an app's self-heal override to on, off or inherit.
func (rt *Router) handlePatchAppSelfHeal(w http.ResponseWriter, r *http.Request) {
	var req appSelfHealRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	switch req.Override {
	case store.SelfHealOn, store.SelfHealOff:
	case store.SelfHealInherit:
		req.Override = ""
	default:
		writeError(w, http.StatusBadRequest, "override must be on, off or inherit")
		return
	}
	if _, ok := rt.loadSelfHealApp(w, r); !ok {
		return
	}
	name := r.PathValue("name")
	// Turning it off only stops automatic restarts, so a protected app allows that.
	if req.Override != store.SelfHealOff && rt.refuseIfProtected(w, r, name) {
		return
	}
	if err := rt.apps.SetServiceSelfHealOverride(r.Context(), name, req.Override); err != nil {
		rt.internalError(w, "api: set self-heal failed", err, slog.String("name", name))
		return
	}
	svc, ok := rt.loadSelfHealApp(w, r)
	if !ok {
		return
	}
	rt.nudgeReconciler()
	writeJSON(w, http.StatusOK, rt.selfHealResource(r, name, svc.Health))
}

// handleListAppProbes returns an app's recent liveness and startup probe results.
func (rt *Router) handleListAppProbes(w http.ResponseWriter, r *http.Request) {
	if _, ok := rt.loadSelfHealApp(w, r); !ok {
		return
	}
	name := r.PathValue("name")
	limit := rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyHealthProbeHistory)
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit must be a positive number")
			return
		}
		limit = min(n, limit)
	}
	res := appProbesResource{Name: name, Limit: limit, Results: []application.ProbeSample{}}
	if rt.probeHistory != nil {
		res.Results = rt.probeHistory.ProbeHistory(name, limit)
	}
	writeJSON(w, http.StatusOK, res)
}
