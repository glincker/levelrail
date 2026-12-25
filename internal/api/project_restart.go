package api

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// projectRestartResponse is POST /api/v1/projects/{id}/restart's response
// body: which apps were restarted and which failed, so a caller can tell
// a full success from a partial one without inspecting individual app
// state afterward.
type projectRestartResponse struct {
	RestartedCount int      `json:"restarted_count"`
	Apps           []string `json:"apps"`
	Failed         []string `json:"failed,omitempty"`
	// Skipped lists apps left running on purpose, with why.
	Skipped []projectSkippedApp `json:"skipped,omitempty"`
}

type projectSkippedApp struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// restartGuard reports why a restart or stop must leave svc alone, "" when it may run.
// ?force=true overrides the disruption budget only, never app protection or a protected environment.
func (rt *Router) restartGuard(r *http.Request, svc store.DesiredService, action string) (string, error) {
	if prot, ok := rt.apps.(appProtectionStore); ok {
		p, err := prot.GetAppProtection(r.Context(), svc.Name)
		if err != nil {
			return "", err
		}
		if p != nil && p.Held {
			return p.Reason, nil
		}
		if p != nil {
			return "app is protected: " + p.Reason, nil
		}
	}
	if svc.Suspended {
		return "", nil
	}
	if action == disruptionRestart {
		if reason, err := rt.protectedRestartReason(r.Context(), svc); err != nil || reason != "" {
			return reason, err
		}
	}
	if err := rt.checkDisruption(r, svc, action); err != nil {
		return err.Error() + " (use force to override)", nil
	}
	return "", nil
}

// handleRestartProject handles POST /api/v1/projects/{id}/restart: force
// every app filed under this project to have its running container
// recreated with no image change, the project-scoped counterpart of
// handleRestartApp (apps.go). No request body; see restartGuard for skips.
//
// One app's restart failing does not stop the rest: each is attempted
// independently and the response reports which succeeded and which
// failed, the same "keep going, report per-item outcome" shape a bulk
// operation over independently-owned resources needs, since an operator
// restarting a whole project's apps would rather see a partial result
// than have one bad app block every other one.
func (rt *Router) handleRestartProject(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx := r.Context()

	if _, err := rt.projects.GetProject(ctx, id); errors.Is(err, store.ErrProjectNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: restart project: get project failed", err, slog.String("id", id))
		return
	}

	services, err := rt.apps.ListDesiredServicesByProject(ctx, id)
	if err != nil {
		rt.internalError(w, "api: restart project: list services failed", err, slog.String("id", id))
		return
	}

	resp := projectRestartResponse{
		Apps:   []string{},
		Failed: []string{},
	}
	actor, err := rt.requestSleepActor(r)
	if err != nil {
		rt.internalError(w, "api: restart project: resolve caller failed", err, slog.String("id", id))
		return
	}
	for _, svc := range services {
		it := sleepBulkItem{Kind: bulkKindApp, Name: svc.Name, Reasons: []sleepBulkReason{}}
		allowed, err := rt.authorizeItemRoute(ctx, actor, AbilityDeploy, "POST /api/v1/apps/{name}/restart", &it)
		if err != nil {
			rt.logger.Error("api: restart project: authorize failed", slog.String("error", err.Error()), slog.String("project_id", id), slog.String("name", svc.Name))
			resp.Failed = append(resp.Failed, svc.Name)
			continue
		}
		if !allowed {
			// An app the caller cannot view is left unnamed.
			if it.Status != bulkNotFound {
				resp.Skipped = append(resp.Skipped, projectSkippedApp{Name: svc.Name, Reason: it.Reasons[0].Detail})
			}
			continue
		}
		reason, err := rt.restartGuard(r, svc, disruptionRestart)
		if err != nil {
			rt.logger.Error("api: restart project: protection check failed", slog.String("error", err.Error()), slog.String("project_id", id), slog.String("name", svc.Name))
			resp.Failed = append(resp.Failed, svc.Name)
			continue
		}
		if reason != "" {
			resp.Skipped = append(resp.Skipped, projectSkippedApp{Name: svc.Name, Reason: reason})
			continue
		}
		if err := rt.restartRequested(ctx, svc.Name, svc.Suspended); err != nil {
			rt.logger.Error("api: restart project: restart app failed", slog.String("error", err.Error()), slog.String("project_id", id), slog.String("name", svc.Name))
			resp.Failed = append(resp.Failed, svc.Name)
			continue
		}
		resp.Apps = append(resp.Apps, svc.Name)
	}
	resp.RestartedCount = len(resp.Apps)

	rt.nudgeReconciler()
	writeJSON(w, http.StatusOK, resp)
}
