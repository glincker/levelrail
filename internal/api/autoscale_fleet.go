package api

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/autoscale"
)

func init() {
	// ref: 110e34dcd473
	// Every policy is checked against the caller's teams, like the per app route.
	tenantRoutes["GET /api/v1/apps-autoscale"] = true
}

const reasonStatusUnavailable = "StatusUnavailable"

type fleetAutoscaleResource struct {
	Apps map[string]autoscale.Status `json:"apps"`
}

// handleFleetAutoscale returns the status of every autoscale policy the caller could read
// through GET /apps/{name}/autoscale.
func (rt *Router) handleFleetAutoscale(w http.ResponseWriter, r *http.Request) {
	c := rt.autoscaleController()
	if c == nil {
		writeError(w, http.StatusNotImplemented, "autoscaling is not available")
		return
	}
	readable, err := rt.perAppReadDecision(r)
	if err != nil {
		rt.internalError(w, "api: fleet autoscale: resolve caller", err)
		return
	}
	policies, err := c.Store.ListAutoscalePolicies(r.Context())
	if err != nil {
		rt.internalError(w, "api: fleet autoscale: list policies", err)
		return
	}
	out := fleetAutoscaleResource{Apps: map[string]autoscale.Status{}}
	for _, p := range policies {
		ok, err := readable(p.App)
		if err != nil {
			rt.internalError(w, "api: fleet autoscale: authorize", err, slog.String("name", p.App))
			return
		}
		if !ok {
			continue
		}
		st, err := c.Status(r.Context(), p.App)
		if errors.Is(err, autoscale.ErrNotFound) {
			continue
		}
		if err != nil {
			slog.WarnContext(r.Context(), "api: fleet autoscale: status", slog.String("name", p.App), slog.String("error", err.Error()))
			// One unreadable app is marked, the others still answer.
			st = autoscale.Status{Policy: p, Condition: autoscale.Condition{
				Reason: reasonStatusUnavailable, Message: "The status of this app could not be read."}}
		}
		out.Apps[p.App] = st
	}
	writeJSON(w, http.StatusOK, out)
}
