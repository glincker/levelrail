package api

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// appDriftResource reports how an app's live desired state differs from the
// last deploy that succeeded. Env values are never shown, only key changes.
type appDriftResource struct {
	AppName          string                   `json:"app_name"`
	Drifted          bool                     `json:"drifted"`
	BaselineDeployID string                   `json:"baseline_deploy_id,omitempty"`
	BaselineSource   string                   `json:"baseline_source,omitempty"`
	Changes          []deployCompareField     `json:"changes"`
	EnvChanges       []deployCompareEnvChange `json:"env_changes"`
	Note             string                   `json:"note"`
}

const appDriftNote = "The baseline is the config recorded by the last successful deploy, which is what app.yaml produced for a git deploy. A change made since through the API, CLI or dashboard shows as drift until the next deploy or an app.yaml sync. Env values are never shown."

// handleAppDrift handles GET /api/v1/apps/{name}/drift.
func (rt *Router) handleAppDrift(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: app drift: load app failed", err, slog.String("name", name))
		return
	}
	out := appDriftResource{AppName: name, Changes: []deployCompareField{}, EnvChanges: []deployCompareEnvChange{}, Note: appDriftNote}
	baseline := rt.latestSucceededAttemptID(r, name)
	if baseline == "" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	from, ok := rt.loadDeployCompareSide(w, r, name, baseline)
	if !ok {
		return
	}
	to := currentDeployCompareSide(*svc)
	out.BaselineDeployID, out.BaselineSource = from.DeployID, from.Source
	if c := diffDeployCompareSides(from, to); c != nil {
		out.Changes = c
	}
	for _, e := range diffDeployCompareEnv(from.Env, to.Env) {
		e.From, e.To = "", ""
		out.EnvChanges = append(out.EnvChanges, e)
	}
	out.Drifted = len(out.Changes) > 0 || len(out.EnvChanges) > 0
	writeJSON(w, http.StatusOK, out)
}
