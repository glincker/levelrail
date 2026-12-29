package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

// ProjectPipelineStore keeps pipeline definitions at project level. The
// project store satisfies it when the database does.
type ProjectPipelineStore interface {
	SaveProjectPipeline(ctx context.Context, p store.ProjectPipeline) (store.ProjectPipeline, error)
	GetProjectPipeline(ctx context.Context, projectID, name string) (store.ProjectPipeline, error)
	ListProjectPipelines(ctx context.Context, projectID string) ([]store.ProjectPipeline, error)
	DeleteProjectPipeline(ctx context.Context, projectID, name string) error
}

type projectPipelineResource struct {
	Project   string    `json:"project"`
	Name      string    `json:"name"`
	YAML      string    `json:"yaml,omitempty"`
	Jobs      int       `json:"jobs"`
	Valid     bool      `json:"valid"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func toProjectPipelineResource(p store.ProjectPipeline, withYAML bool) projectPipelineResource {
	// ref: bac72564dd65
	res := projectPipelineResource{Project: p.ProjectID, Name: p.Name, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}
	def, issues := pipeline.Validate([]byte(p.YAML))
	res.Valid = len(issues) == 0
	if def != nil {
		res.Jobs = len(def.Jobs)
	}
	if withYAML {
		res.YAML = p.YAML
	}
	return res
}

// projectPipelines resolves the store and the project of the request, writing
// the error response itself when either is missing.
func (rt *Router) projectPipelines(w http.ResponseWriter, r *http.Request) (ProjectPipelineStore, string, bool) {
	st, ok := rt.projects.(ProjectPipelineStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "project pipelines are not configured on this control plane")
		return nil, "", false
	}
	id := r.PathValue("id")
	if _, err := rt.projects.GetProject(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrProjectNotFound) {
			writeError(w, http.StatusNotFound, "project not found")
		} else {
			rt.internalError(w, "api: project pipelines: load project", err)
		}
		return nil, "", false
	}
	return st, id, true
}

// handleListProjectPipelines lists the pipeline definitions stored on a project.
func (rt *Router) handleListProjectPipelines(w http.ResponseWriter, r *http.Request) {
	st, id, ok := rt.projectPipelines(w, r)
	if !ok {
		return
	}
	rows, err := st.ListProjectPipelines(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: list project pipelines failed", err)
		return
	}
	out := make([]projectPipelineResource, 0, len(rows))
	for _, p := range rows {
		out = append(out, toProjectPipelineResource(p, false))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetProjectPipeline returns one stored project pipeline with its YAML.
func (rt *Router) handleGetProjectPipeline(w http.ResponseWriter, r *http.Request) {
	st, id, ok := rt.projectPipelines(w, r)
	if !ok {
		return
	}
	p, err := st.GetProjectPipeline(r.Context(), id, r.PathValue("pname"))
	if errors.Is(err, store.ErrProjectPipelineNotFound) {
		writeError(w, http.StatusNotFound, "pipeline not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get project pipeline failed", err)
		return
	}
	writeJSON(w, http.StatusOK, toProjectPipelineResource(p, true))
}

// handlePutProjectPipeline stores a validated project pipeline definition.
// Nothing runs until it is applied to an app.
func (rt *Router) handlePutProjectPipeline(w http.ResponseWriter, r *http.Request) {
	st, id, ok := rt.projectPipelines(w, r)
	if !ok {
		return
	}
	name := r.PathValue("pname")
	if !pipelineNameRe.MatchString(name) {
		writeError(w, http.StatusBadRequest, "name must be 1-64 characters: letters, digits, dash, underscore")
		return
	}
	req, ok := decodeJSON[pipelineSaveRequest](w, r, pipelineBodyLimit)
	if !ok {
		return
	}
	if _, issues := pipeline.Validate([]byte(req.YAML)); len(issues) > 0 {
		rt.writePipelineIssues(w, issues)
		return
	}
	now := time.Now().UTC()
	saved, err := st.SaveProjectPipeline(r.Context(), store.ProjectPipeline{ProjectID: id, Name: name, YAML: req.YAML, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		rt.internalError(w, "api: save project pipeline failed", err)
		return
	}
	writeJSON(w, http.StatusOK, toProjectPipelineResource(saved, true))
}

// handleDeleteProjectPipeline removes a stored project pipeline definition.
func (rt *Router) handleDeleteProjectPipeline(w http.ResponseWriter, r *http.Request) {
	st, id, ok := rt.projectPipelines(w, r)
	if !ok {
		return
	}
	err := st.DeleteProjectPipeline(r.Context(), id, r.PathValue("pname"))
	if errors.Is(err, store.ErrProjectPipelineNotFound) {
		writeError(w, http.StatusNotFound, "pipeline not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete project pipeline failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type applyProjectPipelineRequest struct {
	App string `json:"app"`
}

// handleApplyProjectPipeline saves a project pipeline as the pipeline of one
// app in the project, through the same checks as a direct save.
func (rt *Router) handleApplyProjectPipeline(w http.ResponseWriter, r *http.Request) {
	st, id, ok := rt.projectPipelines(w, r)
	if !ok || !rt.pipelinesReady(w) {
		return
	}
	body, ok := decodeJSON[applyProjectPipelineRequest](w, r, pipelineBodyLimit, decodeMessage("app is required"))
	if !ok {
		return
	}
	if body.App == "" {
		writeError(w, http.StatusBadRequest, "app is required")
		return
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), body.App)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: apply project pipeline: load app", err)
		return
	}
	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusNotFound, "app not found"), appRefs([]string{body.App})...) || !rt.authorizeAgentRefs(w, r, appRef(body.App)) {
		return
	}
	// Checked after authz so an app the caller cannot see never leaks its project.
	if svc.ProjectID != id {
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("app %q is not in this project; move it first with `levelrail-cli apps set-project %s <project-id>`", body.App, body.App))
		return
	}
	pp, err := st.GetProjectPipeline(r.Context(), id, r.PathValue("pname"))
	if errors.Is(err, store.ErrProjectPipelineNotFound) {
		writeError(w, http.StatusNotFound, "pipeline not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: apply project pipeline: load pipeline", err)
		return
	}
	raw, err := json.Marshal(pipelineSaveRequest{Name: pp.Name, YAML: pp.YAML})
	if err != nil {
		rt.internalError(w, "api: apply project pipeline: encode", err)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	r.SetPathValue("name", body.App)
	req, def, ok := rt.decodePipelineSave(w, r)
	if !ok {
		return
	}
	now := time.Now().UTC()
	p := store.Pipeline{ID: newPipelineID(), AppName: body.App, Name: pp.Name, YAML: req.YAML, Enabled: true, CreatedAt: now, UpdatedAt: now}
	if existing, err := rt.pipelineStore.GetPipelineByName(r.Context(), body.App, pp.Name); err == nil {
		p.ID, p.CreatedAt = existing.ID, existing.CreatedAt
		p.Enabled, p.Source = existing.Enabled, existing.Source
	} else if !errors.Is(err, store.ErrPipelineNotFound) {
		rt.internalError(w, "api: apply project pipeline: lookup failed", err)
		return
	}
	if !rt.stampPipelineGrant(w, r, def, &p) {
		return
	}
	saved, err := rt.pipelineStore.SavePipeline(r.Context(), p)
	if err != nil {
		rt.internalError(w, "api: apply project pipeline failed", err)
		return
	}
	writeJSON(w, http.StatusOK, toPipelineResource(saved, true))
}

// handlePipelineGraph returns the jobs and needs edges of a definition for the
// read-only graph. Nothing is saved.
func (rt *Router) handlePipelineGraph(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[pipelineSaveRequest](w, r, pipelineBodyLimit)
	if !ok {
		return
	}
	def, issues := pipeline.Validate([]byte(req.YAML))
	if def == nil {
		rt.writePipelineIssues(w, issues)
		return
	}
	if issues == nil {
		issues = []pipeline.Issue{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"graph": pipeline.BuildGraph(def).WithSourceSteps([]byte(req.YAML)), "issues": issues})
}

type pipelineEditRequest struct {
	YAML string            `json:"yaml"`
	Ops  []pipeline.EditOp `json:"ops"`
}

// handleEditPipeline applies structural edits to a posted definition and returns the new YAML, its graph and warnings without saving.
func (rt *Router) handleEditPipeline(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[pipelineEditRequest](w, r, pipelineBodyLimit)
	if !ok {
		return
	}
	out, err := pipeline.ApplyEdits([]byte(req.YAML), req.Ops)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	def, issues := pipeline.Lint(out)
	if def == nil {
		rt.writePipelineIssues(w, issues)
		return
	}
	if issues == nil {
		issues = []pipeline.Issue{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"yaml": string(out), "graph": pipeline.BuildGraph(def).WithSourceSteps(out), "diagnostics": issues})
}
