package api

import (
	"log/slog"
	"net/http"
)

func init() {
	// ref: b96caa8b124d
	// Every app's flags are checked against the caller's teams, like the per app route.
	tenantRoutes["GET /api/v1/apps-feature-flags"] = true
}

type fleetFeatureFlagsResource struct {
	Apps map[string][]featureFlagResource `json:"apps"`
}

// handleFleetFeatureFlags handles GET /api/v1/apps-feature-flags: the flags of every app
// the caller could read through GET /apps/{name}/flags.
func (rt *Router) handleFleetFeatureFlags(w http.ResponseWriter, r *http.Request) {
	readable, err := rt.perAppReadDecision(r)
	if err != nil {
		rt.internalError(w, "api: fleet feature flags: resolve caller", err)
		return
	}
	flags, err := rt.featureFlags.ListFeatureFlags(r.Context())
	if err != nil {
		rt.internalError(w, "api: fleet feature flags: list", err)
		return
	}
	out := fleetFeatureFlagsResource{Apps: map[string][]featureFlagResource{}}
	decided := map[string]bool{}
	for _, f := range flags {
		ok, seen := decided[f.ServiceName]
		if !seen {
			if ok, err = readable(f.ServiceName); err != nil {
				rt.internalError(w, "api: fleet feature flags: authorize", err, slog.String("name", f.ServiceName))
				return
			}
			decided[f.ServiceName] = ok
		}
		if ok {
			out.Apps[f.ServiceName] = append(out.Apps[f.ServiceName], toFeatureFlagResource(f))
		}
	}
	writeJSON(w, http.StatusOK, out)
}
