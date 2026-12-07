package api

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"

	"github.com/glincker/levelrail/internal/quota"
	"github.com/glincker/levelrail/internal/store"
)

// maxDefaultCPUCores bounds a CPU default so cores times 1e9 cannot overflow nano CPUs.
const (
	maxDefaultCPUCores = 1024
	maxDefaultMemoryMB = 1 << 24
)

// environmentDefaultsStore is the persistence the defaults routes need.
type environmentDefaultsStore interface {
	GetEnvironmentDefaults(ctx context.Context, envID string) (store.EnvironmentDefaults, error)
	SetEnvironmentDefaults(ctx context.Context, d store.EnvironmentDefaults) error
	DeleteEnvironmentDefaults(ctx context.Context, envID string) error
}

type environmentDefaultsResource struct {
	EnvironmentID   string  `json:"environment_id"`
	Name            string  `json:"name"`
	MemoryMB        int64   `json:"memory_mb"`
	CPU             float64 `json:"cpu"`
	RequestMemoryMB int64   `json:"request_memory_mb"`
	RequestCPU      float64 `json:"request_cpu"`
	CanManage       bool    `json:"can_manage"`
}

// setEnvironmentDefaultsRequest changes only the fields it carries.
type setEnvironmentDefaultsRequest struct {
	MemoryMB        *int64   `json:"memory_mb"`
	CPU             *float64 `json:"cpu"`
	RequestMemoryMB *int64   `json:"request_memory_mb"`
	RequestCPU      *float64 `json:"request_cpu"`
}

func environmentDefaultsView(d store.EnvironmentDefaults, name string, canManage bool) environmentDefaultsResource {
	return environmentDefaultsResource{
		EnvironmentID: d.EnvironmentID, Name: name,
		MemoryMB: d.MemoryBytes / bytesPerMB, CPU: float64(d.NanoCPUs) / nanoCPUsPerCore,
		RequestMemoryMB: d.RequestMemoryBytes / bytesPerMB, RequestCPU: float64(d.RequestNanoCPUs) / nanoCPUsPerCore,
		CanManage: canManage,
	}
}

// environmentDefaultsTarget resolves the environment and its owning team the
// same way the environment quota does, so team scope is checked in one place.
func (rt *Router) environmentDefaultsTarget(w http.ResponseWriter, r *http.Request) (environmentDefaultsStore, string, string, bool) {
	db, envID, teamID, ok := rt.quotaTarget(w, r, quota.ScopeEnvironment)
	if !ok {
		return nil, "", "", false
	}
	s, ok := db.(environmentDefaultsStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "environment defaults are not available on this control plane")
		return nil, "", "", false
	}
	return s, envID, teamID, true
}

// handleGetEnvironmentDefaults handles GET /api/v1/environments/{id}/defaults.
func (rt *Router) handleGetEnvironmentDefaults(w http.ResponseWriter, r *http.Request) {
	s, envID, teamID, ok := rt.environmentDefaultsTarget(w, r)
	if !ok {
		return
	}
	caller, err := rt.resolveTeamCaller(r, teamID)
	if err != nil {
		rt.internalError(w, "api: environment defaults: resolve caller", err)
		return
	}
	d, err := s.GetEnvironmentDefaults(r.Context(), envID)
	if err != nil {
		rt.internalError(w, "api: environment defaults: load", err)
		return
	}
	writeJSON(w, http.StatusOK, environmentDefaultsView(d, rt.quotaScopeName(r.Context(), quota.ScopeEnvironment, envID), caller.canManage(teamID)))
}

// handleSetEnvironmentDefaults handles PUT /api/v1/environments/{id}/defaults.
func (rt *Router) handleSetEnvironmentDefaults(w http.ResponseWriter, r *http.Request) {
	s, envID, teamID, ok := rt.environmentDefaultsTarget(w, r)
	if !ok {
		return
	}
	caller, err := rt.resolveTeamCaller(r, teamID)
	if err != nil {
		rt.internalError(w, "api: environment defaults: resolve caller", err)
		return
	}
	if !caller.canManage(teamID) {
		writeError(w, http.StatusForbidden, "changing environment defaults needs the team admin or owner role")
		return
	}
	var req setEnvironmentDefaultsRequest
	if !decodeReq(w, r, &req) {
		return
	}
	cur, err := s.GetEnvironmentDefaults(r.Context(), envID)
	if err != nil {
		rt.internalError(w, "api: environment defaults: load", err)
		return
	}
	next, err := req.applyTo(cur)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.SetEnvironmentDefaults(r.Context(), next); err != nil {
		rt.internalError(w, "api: environment defaults: save", err)
		return
	}
	rt.recordTeamEvent(r, teamID, caller.userID, "environment.defaults.updated", envID, "environment defaults set")
	writeJSON(w, http.StatusOK, environmentDefaultsView(next, rt.quotaScopeName(r.Context(), quota.ScopeEnvironment, envID), true))
}

// handleDeleteEnvironmentDefaults handles DELETE /api/v1/environments/{id}/defaults.
func (rt *Router) handleDeleteEnvironmentDefaults(w http.ResponseWriter, r *http.Request) {
	s, envID, teamID, ok := rt.environmentDefaultsTarget(w, r)
	if !ok {
		return
	}
	caller, err := rt.resolveTeamCaller(r, teamID)
	if err != nil {
		rt.internalError(w, "api: environment defaults: resolve caller", err)
		return
	}
	if !caller.canManage(teamID) {
		writeError(w, http.StatusForbidden, "changing environment defaults needs the team admin or owner role")
		return
	}
	if err := s.DeleteEnvironmentDefaults(r.Context(), envID); err != nil {
		rt.internalError(w, "api: environment defaults: delete", err)
		return
	}
	rt.recordTeamEvent(r, teamID, caller.userID, "environment.defaults.cleared", envID, "environment defaults cleared")
	writeJSON(w, http.StatusOK, environmentDefaultsView(store.EnvironmentDefaults{EnvironmentID: envID}, rt.quotaScopeName(r.Context(), quota.ScopeEnvironment, envID), true))
}

// applyTo merges the request over cur and validates the result.
func (req setEnvironmentDefaultsRequest) applyTo(cur store.EnvironmentDefaults) (store.EnvironmentDefaults, error) {
	next := cur
	for _, mb := range []*int64{req.MemoryMB, req.RequestMemoryMB} {
		if mb != nil && (*mb < 0 || *mb > maxDefaultMemoryMB) {
			return cur, fmt.Errorf("memory values must be between 0 and %d MB; use 0 for none", maxDefaultMemoryMB)
		}
	}
	if req.MemoryMB != nil {
		next.MemoryBytes = *req.MemoryMB * bytesPerMB
	}
	if req.RequestMemoryMB != nil {
		next.RequestMemoryBytes = *req.RequestMemoryMB * bytesPerMB
	}
	cpu := func(v *float64, dst *int64) error {
		if v == nil {
			return nil
		}
		if *v < 0 || *v > maxDefaultCPUCores || math.IsNaN(*v) || math.IsInf(*v, 0) {
			return fmt.Errorf("cpu values must be between 0 and %d cores; use 0 for none", maxDefaultCPUCores)
		}
		*dst = int64(*v * nanoCPUsPerCore)
		return nil
	}
	if err := cpu(req.CPU, &next.NanoCPUs); err != nil {
		return cur, err
	}
	if err := cpu(req.RequestCPU, &next.RequestNanoCPUs); err != nil {
		return cur, err
	}
	if next.MemoryBytes > 0 && next.RequestMemoryBytes > next.MemoryBytes {
		return cur, errors.New("request_memory_mb cannot exceed memory_mb")
	}
	if next.NanoCPUs > 0 && next.RequestNanoCPUs > next.NanoCPUs {
		return cur, errors.New("request_cpu cannot exceed cpu")
	}
	return next, nil
}

// environmentResourceDefaults returns the defaults of envID, or zero when the
// environment has none or the store lacks support.
func (rt *Router) environmentResourceDefaults(ctx context.Context, envID string) store.EnvironmentDefaults {
	if envID == "" {
		return store.EnvironmentDefaults{}
	}
	s, ok := rt.quotaDB().(environmentDefaultsStore)
	if !ok {
		return store.EnvironmentDefaults{}
	}
	d, err := s.GetEnvironmentDefaults(ctx, envID)
	if err != nil {
		rt.logger.Warn("api: environment defaults lookup failed", "environment_id", envID, "error", err.Error())
		return store.EnvironmentDefaults{}
	}
	return d
}

// authorizeCreateEnvironment reports whether envID may be used by a create in
// projectID: same team, and either that project's own environment or a global one.
func (rt *Router) authorizeCreateEnvironment(ctx context.Context, envID, projectID string) bool {
	if envID == "" {
		return true
	}
	db, ok := rt.quotaDB().(interface {
		TeamOfEnvironment(context.Context, string) (store.ResourceOwner, error)
		TeamOfProject(context.Context, string) (string, error)
	})
	if !ok || rt.environments == nil {
		return false
	}
	env, err := rt.environments.GetEnvironment(ctx, envID)
	if err != nil {
		return false
	}
	owner, err := db.TeamOfEnvironment(ctx, envID)
	if err != nil {
		return false
	}
	team := store.DefaultTeamID
	if projectID != "" {
		if team, err = db.TeamOfProject(ctx, projectID); err != nil {
			return false
		}
	}
	return owner.TeamID == team && (env.ProjectID == projectID || env.Scope == store.EnvironmentScopeGlobal)
}
