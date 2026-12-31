package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// riskyApprovedKey carries the approval a handler replays.
type riskyApprovedKey struct{}

// riskyProject reports whether the project of env opted in to second admin approval.
func (rt *Router) riskyProject(ctx context.Context, projectID string) bool {
	// ref: 94d678d81006
	if projectID == "" || rt.runtimeSettings == nil {
		return false
	}
	ids, err := rt.runtimeSettings.ListChecked(ctx, runtimesettings.KeyApprovalsRiskyProjects)
	if err != nil {
		// An unreadable list keeps the approval step instead of skipping it.
		rt.logger.Error("api: read approval projects failed", slog.String("error", err.Error()), slog.String("project_id", projectID))
		return true
	}
	return slices.Contains(ids, projectID)
}

// riskyDeployGate returns the production environment of an opted in project, so a
// deploy there waits for approval like a protected one.
func (rt *Router) riskyDeployGate(ctx context.Context, env store.Environment) bool {
	if env.ID == "" || rt.runtimeSettings == nil {
		return false
	}
	env.Protected = false
	held, err := DeployNeedsApproval(ctx, rt.runtimeSettings, env)
	if err != nil {
		rt.logger.Error("api: check deploy approval failed, holding", slog.String("error", err.Error()), slog.String("environment_id", env.ID))
	}
	return held || err != nil
}

// deployNeedsApproval is the one test for whether a deploy into env waits for approval.
func (rt *Router) deployNeedsApproval(ctx context.Context, env store.Environment) bool {
	return env.Protected || rt.riskyDeployGate(ctx, env)
}

// DeployNeedsApproval is deployNeedsApproval for callers outside this package; an
// unreadable setting is an error, so the caller refuses.
func DeployNeedsApproval(ctx context.Context, settings *runtimesettings.Service, env store.Environment) (bool, error) {
	if env.Protected {
		return true, nil
	}
	if env.ProjectID == "" || !strings.EqualFold(env.Name, "production") {
		return false, nil
	}
	ids, err := settings.ListChecked(ctx, runtimesettings.KeyApprovalsRiskyProjects)
	if err != nil {
		return false, fmt.Errorf("read approval projects: %w", err)
	}
	return slices.Contains(ids, env.ProjectID), nil
}

// approvalStateText names why env holds deploys, for refusal messages.
func approvalStateText(env store.Environment) string {
	if env.Protected {
		return "this app is in a protected environment: "
	}
	return "deploys to this app's production environment need approval: "
}

// riskyAppGate resolves the app's environment and returns it when the app's project opted in.
// An error means the gate could not be checked, so the caller must not go ahead.
func (rt *Router) riskyAppGate(ctx context.Context, envID string) (store.Environment, bool, error) {
	if envID == "" || rt.environments == nil {
		return store.Environment{}, false, nil
	}
	env, err := rt.environments.GetEnvironment(ctx, envID)
	if errors.Is(err, store.ErrEnvironmentNotFound) {
		return store.Environment{}, false, nil
	}
	if err != nil {
		rt.logger.Error("api: read environment for approval failed", slog.String("error", err.Error()), slog.String("environment_id", envID))
		return store.Environment{}, true, err
	}
	if !rt.riskyProject(ctx, env.ProjectID) {
		return store.Environment{}, false, nil
	}
	return env, true, nil
}

// holdRiskyAction parks a delete or restore as an approval. It returns true when it
// answered the request, so the caller stops; false means no gate applies. heldPath is the request
// path to replay when it carries options, else empty.
func (rt *Router) holdRiskyAction(w http.ResponseWriter, r *http.Request, envID, name, action, heldPath string) bool {
	if r.Context().Value(riskyApprovedKey{}) != nil {
		return false
	}
	env, ok, err := rt.riskyAppGate(r.Context(), envID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "could not check whether this action needs approval, try again")
		return true
	}
	if !ok {
		return false
	}
	// Not the app lock, which callers may hold: two identical requests at once must not both file.
	defer lockAppName("approval/" + name)()
	approval, ok, err := rt.pendingOwnApproval(r, store.DeployApproval{Action: action, ServiceName: name, EnvironmentID: env.ID, HeldPath: heldPath})
	if err != nil {
		rt.internalError(w, "api: find pending approval failed", err, slog.String("name", name))
		return true
	}
	if !ok {
		approval, ok = rt.requestDeployApproval(w, r, env, name, "", action, "", deployApprovalOptions{heldPath: heldPath})
	}
	if ok {
		writeJSON(w, http.StatusAccepted, deployTriggerResult{PendingApproval: &approval})
	}
	return true
}

// applyRiskyApproval replays the delete or restore through its own handler once approved,
// with the gate lifted for this one call.
func (rt *Router) applyRiskyApproval(ctx context.Context, a store.DeployApproval) (deployApprovalDecisionResponse, error) {
	method, path, h := http.MethodDelete, "/api/v1/apps/"+a.ServiceName+approvedDeleteQuery(a.HeldPath), rt.handleDeleteApp
	if a.Action == store.DeployApprovalActionRestoreApp {
		method, path, h = http.MethodPost, "/api/v1/recently-deleted/app/"+a.ServiceName+"/restore", rt.handleRestoreRecentlyDeleted
	}
	req := httptest.NewRequestWithContext(context.WithValue(ctx, riskyApprovedKey{}, a), method, path, nil)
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
	// A cleanup that failed or stayed unclear must reach the approver, the requester sees no answer.
	var out deployApprovalDecisionResponse
	var done struct {
		Cleanup     []removalResult   `json:"cleanup"`
		VolumesKept []unremovedVolume `json:"volumes_kept"`
		Status      string            `json:"status"`
	}
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &done); err != nil {
			rt.logger.Warn("api: read approved action result failed", slog.String("id", a.ID), slog.String("error", err.Error()))
		}
	}
	out.Cleanup = done.Cleanup
	out.VolumesKept = done.VolumesKept
	out.TeardownPending = done.Status == statusTeardownPending
	return out, nil
}
