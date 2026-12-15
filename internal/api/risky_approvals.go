package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type riskyApprovedKey struct{}

// riskyProject reports whether the project of env opted in to second admin approval.
func (rt *Router) riskyProject(ctx context.Context, projectID string) bool {
	// ref: 94d678d81006
	if projectID == "" || rt.runtimeSettings == nil {
		return false
	}
	return slices.Contains(rt.runtimeSettings.List(ctx, runtimesettings.KeyApprovalsRiskyProjects), projectID)
}

// riskyDeployGate returns the production environment of an opted in project, so a
// deploy there waits for approval like a protected one.
func (rt *Router) riskyDeployGate(ctx context.Context, env store.Environment) bool {
	return env.ID != "" && strings.EqualFold(env.Name, "production") && rt.riskyProject(ctx, env.ProjectID)
}

// riskyAppGate resolves the app's environment and returns it when the app's project opted in.
func (rt *Router) riskyAppGate(ctx context.Context, envID string) (store.Environment, bool) {
	if envID == "" || rt.environments == nil {
		return store.Environment{}, false
	}
	env, err := rt.environments.GetEnvironment(ctx, envID)
	if err != nil || !rt.riskyProject(ctx, env.ProjectID) {
		return store.Environment{}, false
	}
	return env, true
}

// holdRiskyAction parks a delete or restore as an approval. It returns true when it
// answered the request, so the caller stops; false means no gate applies.
func (rt *Router) holdRiskyAction(w http.ResponseWriter, r *http.Request, envID, name, action string) bool {
	if r.Context().Value(riskyApprovedKey{}) != nil {
		return false
	}
	env, ok := rt.riskyAppGate(r.Context(), envID)
	if !ok {
		return false
	}
	approval, ok := rt.requestDeployApproval(w, r, env, name, "", action, "", deployApprovalOptions{})
	if ok {
		writeJSON(w, http.StatusAccepted, deployTriggerResult{PendingApproval: &approval})
	}
	return true
}

// applyRiskyApproval replays the delete or restore through its own handler once approved,
// with the gate lifted for this one call.
func (rt *Router) applyRiskyApproval(ctx context.Context, a store.DeployApproval) (deployApprovalDecisionResponse, error) {
	method, path, h := http.MethodDelete, "/api/v1/apps/"+a.ServiceName, rt.handleDeleteApp
	if a.Action == store.DeployApprovalActionRestoreApp {
		method, path, h = http.MethodPost, "/api/v1/recently-deleted/app/"+a.ServiceName+"/restore", rt.handleRestoreRecentlyDeleted
	}
	req := httptest.NewRequestWithContext(context.WithValue(ctx, riskyApprovedKey{}, true), method, path, nil)
	req.SetPathValue("name", a.ServiceName)
	req.SetPathValue("kind", store.RecentlyDeletedApp)
	rec := httptest.NewRecorder()
	h(rec, req)
	if rec.Code >= 400 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &e)
		return deployApprovalDecisionResponse{}, &deployApprovalDecisionError{rec.Code, "approved action failed: " + e.Error}
	}
	return deployApprovalDecisionResponse{}, nil
}
