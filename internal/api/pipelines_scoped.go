package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

// instancePipelines runs next with the instance as the pipeline owner.
func (rt *Router) instancePipelines(next http.HandlerFunc) http.HandlerFunc {
	// ref: aabb7afc3e90
	return func(w http.ResponseWriter, r *http.Request) {
		rt.withPipelineOwner(w, r, store.InstancePipelineOwner(), next)
	}
}

// projectScopedPipelines runs next with the project in the path as the owner.
func (rt *Router) projectScopedPipelines(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if rt.projects == nil {
			writeError(w, http.StatusNotImplemented, "projects are not configured on this control plane")
			return
		}
		if _, err := rt.projects.GetProject(r.Context(), id); errors.Is(err, store.ErrProjectNotFound) {
			writeError(w, http.StatusNotFound, "project not found")
			return
		} else if err != nil {
			rt.internalError(w, "api: scoped pipelines: load project", err)
			return
		}
		rt.withPipelineOwner(w, r, store.ProjectPipelineOwner(id), next)
	}
}

// withPipelineOwner hands the shared pipeline handlers the owner key as their
// app. A caller limited to some environments is refused, since a scoped
// pipeline belongs to none of them.
func (rt *Router) withPipelineOwner(w http.ResponseWriter, r *http.Request, owner string, next http.HandlerFunc) {
	if !rt.pipelinesReady(w) {
		return
	}
	principalType, principalID, _, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: scoped pipelines: resolve caller", err)
		return
	}
	vis, err := rt.principalVisibility(r.Context(), principalType, principalID)
	if err != nil {
		rt.internalError(w, "api: scoped pipelines: resolve visibility", err)
		return
	}
	if vis.Restricted {
		writeError(w, http.StatusNotFound, "pipeline not found")
		return
	}
	r.SetPathValue("name", owner)
	if rid := r.PathValue("rid"); rid != "" {
		r.SetPathValue("id", rid)
	}
	next(w, r)
}

// scopedOwnerResource reads the owner key, since withPipelineOwner has already
// replaced the path id with the run id.
func scopedOwnerResource(r *http.Request) string {
	return strings.TrimPrefix(r.PathValue("name"), "@")
}

// stillUnrestricted re-runs withPipelineOwner's visibility refusal, failing closed.
func (rt *Router) stillUnrestricted(ctx context.Context, r *http.Request) bool {
	principalType, principalID, _, err := rt.resolveCaller(ctx, r)
	if err != nil {
		return false
	}
	vis, err := rt.principalVisibility(ctx, principalType, principalID)
	if err != nil {
		rt.logger.Warn("api: scoped stream visibility lookup failed", slog.String("error", err.Error()))
		return false
	}
	return !vis.Restricted
}

// handleListScopedPipelines lists the pipelines of a project or the instance.
func (rt *Router) handleListScopedPipelines(w http.ResponseWriter, r *http.Request) {
	rt.writePipelineList(w, r, r.PathValue("name"))
}

// handleListScopedPipelineRuns lists the runs of a project's or the instance's pipelines.
func (rt *Router) handleListScopedPipelineRuns(w http.ResponseWriter, r *http.Request) {
	rt.writePipelineRunList(w, r, r.PathValue("name"))
}

func (rt *Router) decodeScopedPipeline(w http.ResponseWriter, r *http.Request) (pipelineSaveRequest, *pipeline.Definition, bool) {
	req, ok := decodeJSON[pipelineSaveRequest](w, r, pipelineBodyLimit)
	if !ok {
		return req, nil, false
	}
	def, issues := pipeline.Validate([]byte(req.YAML))
	if len(issues) == 0 {
		scope, _ := store.ParsePipelineOwner(r.PathValue("name"))
		issues = pipeline.ScopedIssues(def, scope)
	}
	if len(issues) > 0 {
		rt.writePipelineIssues(w, issues)
		return req, nil, false
	}
	if !rt.authorizeProjectEnvRefs(w, r, def) {
		return req, nil, false
	}
	return req, def, true
}

// authorizeProjectEnvRefs holds secret references to write:sensitive and vars
// to read, which a project only IAM grant does not give.
func (rt *Router) authorizeProjectEnvRefs(w http.ResponseWriter, r *http.Request, def *pipeline.Definition) bool {
	secrets, vars := pipeline.ProjectEnvRefs(def)
	if secrets {
		allowed, err := rt.callerMayReadProjectSecrets(r)
		if err != nil {
			rt.internalError(w, "api: scoped pipelines: authorize secrets", err)
			return false
		}
		if !allowed {
			writeError(w, http.StatusForbidden, "a pipeline that reads project secrets requires the write:sensitive ability")
			return false
		}
	}
	if vars && !rt.callerHasAbility(r, AbilityRead) {
		writeError(w, http.StatusForbidden, "a pipeline that reads project vars requires the read ability")
		return false
	}
	return true
}

func (rt *Router) callerMayReadProjectSecrets(r *http.Request) (bool, error) {
	if !rt.callerHasAbility(r, AbilityWriteSensitive) {
		return false, nil
	}
	if _, restricted := rt.restrictedAgent(r); restricted {
		return false, nil
	}
	principalType, principalID, _, err := rt.callerPrincipal(r)
	if err != nil {
		return false, err
	}
	policies, err := rt.policies.ListPoliciesForPrincipal(r.Context(), principalType, principalID)
	if err != nil {
		return false, err
	}
	_, projectID := store.ParsePipelineOwner(r.PathValue("name"))
	return projectSecretsAllowed([]string{AbilityWriteSensitive}, policies, projectID), nil
}

// stampSecretGrant records who vouches for def's secret references, so each run can re-check them.
func (rt *Router) stampSecretGrant(w http.ResponseWriter, r *http.Request, def *pipeline.Definition, p *store.Pipeline) bool {
	p.GrantType, p.GrantID, p.GrantPins = "", "", ""
	if secrets, _ := pipeline.ProjectEnvRefs(def); !secrets {
		return true
	}
	principalType, principalID, _, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: scoped pipelines: resolve author", err)
		return false
	}
	p.GrantType, p.GrantID = principalType, principalID
	return true
}

// handleCreateScopedPipeline saves a new pipeline for a project or the instance.
func (rt *Router) handleCreateScopedPipeline(w http.ResponseWriter, r *http.Request) {
	req, def, ok := rt.decodeScopedPipeline(w, r)
	if !ok {
		return
	}
	name := req.Name
	if name == "" {
		name = def.Name
	}
	if !pipelineNameRe.MatchString(name) {
		writeError(w, http.StatusBadRequest, "name must be 1-64 characters: letters, digits, dash, underscore")
		return
	}
	owner := r.PathValue("name")
	now := time.Now().UTC()
	p := store.Pipeline{ID: newPipelineID(), AppName: owner, Name: name, YAML: req.YAML, Enabled: req.Enabled == nil || *req.Enabled, CreatedAt: now, UpdatedAt: now}
	if !rt.stampSecretGrant(w, r, def, &p) {
		return
	}
	saved, err := rt.pipelineStore.CreatePipeline(r.Context(), p)
	if errors.Is(err, store.ErrPipelineExists) {
		writeError(w, http.StatusConflict, "a pipeline with this name already exists")
		return
	}
	if err != nil {
		rt.internalError(w, "api: create pipeline failed", err)
		return
	}
	writeJSON(w, http.StatusCreated, toPipelineResource(saved, true))
}

// handleUpdateScopedPipeline replaces a project or instance pipeline definition.
func (rt *Router) handleUpdateScopedPipeline(w http.ResponseWriter, r *http.Request) {
	existing, ok := rt.loadPipeline(w, r)
	if !ok {
		return
	}
	req, def, ok := rt.decodeScopedPipeline(w, r)
	if !ok || !rt.stampSecretGrant(w, r, def, &existing) {
		return
	}
	existing.YAML = req.YAML
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	existing.UpdatedAt = time.Now().UTC()
	saved, err := rt.pipelineStore.SavePipeline(r.Context(), existing)
	if err != nil {
		rt.internalError(w, "api: update pipeline failed", err)
		return
	}
	writeJSON(w, http.StatusOK, toPipelineResource(saved, true))
}
