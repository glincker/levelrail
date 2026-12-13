package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// maxArtifactRetention bounds the per-project values to something sensible (ten years of days, a million runs).
const maxArtifactRetention = 3650

// ArtifactRetentionStore is the per-project artifact limits. *store.DB satisfies it.
type ArtifactRetentionStore interface {
	GetProjectArtifactRetention(ctx context.Context, projectID string) (store.ProjectArtifactRetention, bool, error)
	SetProjectArtifactRetention(ctx context.Context, r store.ProjectArtifactRetention) error
	DeleteProjectArtifactRetention(ctx context.Context, projectID string) error
}

// SetArtifactRetention enables the per-project artifact retention routes.
func (rt *Router) SetArtifactRetention(s ArtifactRetentionStore) { rt.artifactRetention = s }

// artifactRetentionResource is the per-project artifact retention on the wire. Own is false when the
// project follows the global defaults, then keep_runs and keep_days show those defaults.
type artifactRetentionResource struct {
	ProjectID string `json:"project_id"`
	KeepRuns  int    `json:"keep_runs"`
	KeepDays  int    `json:"keep_days"`
	Own       bool   `json:"own"`
}

type setArtifactRetentionRequest struct {
	KeepRuns int `json:"keep_runs"`
	KeepDays int `json:"keep_days"`
}

func (rt *Router) artifactRetentionTarget(w http.ResponseWriter, r *http.Request) (string, bool) {
	// ref: 00fda76eaf15
	if rt.artifactRetention == nil {
		writeError(w, http.StatusNotImplemented, "artifact retention is not available")
		return "", false
	}
	id := r.PathValue("id")
	if _, err := rt.projects.GetProject(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrProjectNotFound) {
			writeError(w, http.StatusNotFound, "project not found")
		} else {
			rt.internalError(w, "api: artifact retention: load project", err)
		}
		return "", false
	}
	return id, true
}

func (rt *Router) artifactRetentionView(ctx context.Context, id string) (artifactRetentionResource, error) {
	cur, own, err := rt.artifactRetention.GetProjectArtifactRetention(ctx, id)
	if err != nil {
		return artifactRetentionResource{}, err
	}
	out := artifactRetentionResource{ProjectID: id, Own: own, KeepRuns: cur.KeepRuns, KeepDays: cur.KeepDays}
	if !own && rt.runtimeSettings != nil {
		out.KeepRuns = rt.runtimeSettings.Int(ctx, runtimesettings.KeyArtifactKeepRuns)
		out.KeepDays = rt.runtimeSettings.Int(ctx, runtimesettings.KeyArtifactKeepDays)
	}
	return out, nil
}

// handleGetArtifactRetention returns a project's artifact limits, or the global defaults when it has none of its own.
func (rt *Router) handleGetArtifactRetention(w http.ResponseWriter, r *http.Request) {
	id, ok := rt.artifactRetentionTarget(w, r)
	if !ok {
		return
	}
	out, err := rt.artifactRetentionView(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: artifact retention: load", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleSetArtifactRetention stores a project's own artifact limits; 0 means no limit on that axis.
func (rt *Router) handleSetArtifactRetention(w http.ResponseWriter, r *http.Request) {
	id, ok := rt.artifactRetentionTarget(w, r)
	if !ok {
		return
	}
	var req setArtifactRetentionRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.KeepRuns < 0 || req.KeepDays < 0 || req.KeepRuns > maxArtifactRetention || req.KeepDays > maxArtifactRetention {
		writeError(w, http.StatusBadRequest, "keep_runs and keep_days must be between 0 and 3650, 0 means no limit")
		return
	}
	if err := rt.artifactRetention.SetProjectArtifactRetention(r.Context(), store.ProjectArtifactRetention{ProjectID: id, KeepRuns: req.KeepRuns, KeepDays: req.KeepDays}); err != nil {
		rt.internalError(w, "api: artifact retention: save", err)
		return
	}
	out, err := rt.artifactRetentionView(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: artifact retention: load", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleDeleteArtifactRetention drops a project's own artifact limits so the global defaults apply again.
func (rt *Router) handleDeleteArtifactRetention(w http.ResponseWriter, r *http.Request) {
	id, ok := rt.artifactRetentionTarget(w, r)
	if !ok {
		return
	}
	if err := rt.artifactRetention.DeleteProjectArtifactRetention(r.Context(), id); err != nil {
		rt.internalError(w, "api: artifact retention: delete", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
