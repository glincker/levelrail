package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// promoteNextEnvironment is the `to` value that means "the environment after
// the source app's own one".
const promoteNextEnvironment = "next"

type ladderStep struct {
	name      string
	kind      string
	protected bool
}

// environmentLadder is the standard promotion order. Production is protected,
// so a promotion into it goes through the approval hold.
var environmentLadder = []ladderStep{
	{"dev", store.EnvironmentKindDev, false},
	{"staging", store.EnvironmentKindUAT, false},
	{"production", store.EnvironmentKindProduction, true},
}

type environmentLadderResult struct {
	Created  []environmentResource `json:"created"`
	Existing []environmentResource `json:"existing"`
}

// handleCreateEnvironmentLadder creates dev, staging and production for a project in promotion order.
// Names the project already has are kept, so a repeat call is safe.
func (rt *Router) handleCreateEnvironmentLadder(w http.ResponseWriter, r *http.Request) {
	// ref: b92db2e031c7
	projectID := r.PathValue("id")
	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusNotFound, "project not found"), projectRef(projectID)) {
		return
	}
	if _, err := rt.projects.GetProject(r.Context(), projectID); errors.Is(err, store.ErrProjectNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	have, err := rt.environments.ListEnvironmentsByProject(r.Context(), projectID)
	if err != nil {
		rt.internalError(w, "api: environment ladder: list failed", err, slog.String("project_id", projectID))
		return
	}
	byName := make(map[string]store.Environment, len(have))
	for _, e := range have {
		byName[strings.ToLower(e.Name)] = e
	}
	out := environmentLadderResult{Created: []environmentResource{}, Existing: []environmentResource{}}
	for i, step := range environmentLadder {
		if e, ok := byName[step.name]; ok {
			// An environment made before the ladder has sort order 0 and would list first.
			if e.SortOrder == 0 {
				order := (i + 1) * 10
				if err := rt.environments.UpdateEnvironment(r.Context(), e.ID, store.EnvironmentPatch{SortOrder: &order}); err != nil {
					rt.internalError(w, "api: environment ladder: reorder failed", err, slog.String("name", step.name))
					return
				}
				e.SortOrder = order
			}
			out.Existing = append(out.Existing, toEnvironmentResource(e))
			continue
		}
		id, err := randomEnvironmentID()
		if err != nil {
			rt.internalError(w, "api: environment ladder: generate id failed", err)
			return
		}
		e := store.Environment{ID: id, ProjectID: projectID, Name: step.name, Protected: step.protected, Kind: step.kind, SortOrder: (i + 1) * 10, CreatedAt: time.Now().UTC().Format(time.RFC3339)}
		if err := rt.environments.SaveEnvironment(r.Context(), e); err != nil {
			rt.internalError(w, "api: environment ladder: save failed", err, slog.String("name", step.name))
			return
		}
		out.Created = append(out.Created, toEnvironmentResource(e))
	}
	writeJSON(w, http.StatusOK, out)
}

// appProject is the app's project, or its environment's when the app was only
// given an environment (assigning one does not set the project).
func (rt *Router) appProject(ctx context.Context, svc store.DesiredService) (string, error) {
	if svc.ProjectID != "" || svc.EnvironmentID == "" {
		return svc.ProjectID, nil
	}
	env, err := rt.environments.GetEnvironment(ctx, svc.EnvironmentID)
	if errors.Is(err, store.ErrEnvironmentNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("load environment %q: %w", svc.EnvironmentID, err)
	}
	return env.ProjectID, nil
}

// nextEnvironment returns the environment after the source app's own one in
// the project's sort order. The message is for the caller when there is none.
func (rt *Router) nextEnvironment(ctx context.Context, source store.DesiredService) (string, string) {
	if source.EnvironmentID == "" {
		return "", "app " + source.Name + " is not tagged with an environment, so there is no next one; pass an explicit environment id"
	}
	projectID, err := rt.appProject(ctx, source)
	if err != nil {
		return "", ""
	}
	envs, err := rt.environments.ListEnvironmentsByProject(ctx, projectID)
	if err != nil {
		return "", ""
	}
	for i, e := range envs {
		if e.ID == source.EnvironmentID && i+1 < len(envs) {
			return envs[i+1].ID, ""
		}
	}
	return "", "there is no environment after the one app " + source.Name + " is in; create one or pass an explicit environment id"
}
