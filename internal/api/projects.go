package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Package note (projects.go): a project is the repo plan's Phase 4 note
// made explicit: "Teams, projects, environments, RBAC
// with a small role set. Resist the urge to build a permission matrix."
// This file is deliberately *not* that. There is no owner, no member
// list, no per-project ability of any kind: a project is purely an
// optional label an app or database can be filed under
// (migrations/0022_projects.sql's own comment), and the single admin
// user sees every project and every app/database regardless of
// membership, exactly the way it already sees everything else. No auth
// change of any kind lives in this file; every route below is gated by
// the same requireAbility(AbilityRead/AbilityWrite, ...) shape apps.go
// and databases.go already use, nothing new.
//
// GET /api/v1/projects/{id}/apps and /databases (project_resources.go) reuse
// the global list handlers narrowed by project_id.

// projectResource is the wire shape for a project: store.Project as-is,
// the same direct-marshal choice appResource/databaseResource/
// backupTargetResource all make for their own store types.
type projectResource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
	OrgID     string `json:"org_id,omitempty"`
	// DefaultEnvironmentID is the environment a create in this project joins when it names none.
	DefaultEnvironmentID string `json:"default_environment_id,omitempty"`
	// Summary is set on the list only: environments, last deploy and stack kinds of what the caller can read.
	Summary *projectSummary `json:"summary,omitempty"`
}

func toProjectResource(p store.Project) projectResource {
	return projectResource{ID: p.ID, Name: p.Name, CreatedAt: p.CreatedAt, OrgID: p.OrgID}
}

// createProjectRequest is POST /api/v1/projects's body: just a name,
// the only field a caller ever chooses (id is minted server-side,
// created_at is server-set).
type createProjectRequest struct {
	Name string `json:"name"`
	// TeamID files the project under a team; empty picks the switcher's team,
	// then the caller's only team, then the default team.
	TeamID string `json:"team_id,omitempty"`
}

// handleListProjects handles GET /api/v1/projects.
func (rt *Router) handleListProjects(w http.ResponseWriter, r *http.Request) {
	projects, err := rt.projects.ListProjects(r.Context())
	if err == nil {
		projects, err = rt.filterProjects(r, projects)
	}
	var vis store.Visibility
	if err == nil {
		vis, err = rt.requestVisibility(r)
	}
	if err == nil {
		projects, err = rt.keepGrantedProjects(r.Context(), vis, projects)
	}
	if err != nil {
		rt.internalError(w, "api: list projects failed", err)
		return
	}
	out := make([]projectResource, 0, len(projects))
	for _, p := range projects {
		out = append(out, toProjectResource(p))
	}
	if s, ok := rt.defaultEnvStore(); ok {
		if defaults, derr := s.DefaultEnvironmentIDs(r.Context()); derr == nil {
			for i := range out {
				out[i].DefaultEnvironmentID = visibleDefaultEnvironment(vis, defaults[out[i].ID])
			}
		}
	}
	rt.attachProjectSummaries(r, out)
	sortQuery(r, out, map[string]func(a, b projectResource) int{
		"name": func(a, b projectResource) int {
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		},
		"created": func(a, b projectResource) int { return strings.Compare(a.CreatedAt, b.CreatedAt) },
	})
	writeJSON(w, http.StatusOK, pageQueryDefault(w, r, out, ctxListMaxLimit(r.Context())))
}

// handleGetProject handles GET /api/v1/projects/{id}, the same
// get-by-id shape every other resource in this router has
// (GET /apps/{name}, GET /databases/{name}, GET /nodes/{id}); the
// project detail page needs this to resolve the project's own name,
// separately from the filtered app/database lists it renders alongside
// it (see this file's own package doc comment for why those stay
// client-side filters of the existing list endpoints, not a new
// server-side filtered route).
func (rt *Router) handleGetProject(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "project not found"), projectRef(id)) {
		return
	}

	p, err := rt.requestProject(r, id)
	if errors.Is(err, store.ErrProjectNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get project failed", err, slog.String("id", id))
		return
	}
	vis, err := rt.requestVisibility(r)
	if err != nil {
		rt.internalError(w, "api: get project: visibility", err, slog.String("id", id))
		return
	}
	res := rt.projectResourceWithDefault(r.Context(), p)
	res.DefaultEnvironmentID = visibleDefaultEnvironment(vis, res.DefaultEnvironmentID)
	writeJSON(w, http.StatusOK, res)
}

// handleCreateProject creates a project that groups apps and databases.
//
// handleCreateProject handles POST /api/v1/projects. No conflict check
// against an existing name: migrations/0022_projects.sql's own comment
// explains why project names are deliberately not unique, a project is
// always addressed by id, never by name, so there is no duplicate-name
// case to reject the way handleCreateApp/handleCreateDatabase reject a
// duplicate name (which *is* how those resources are addressed).
func (rt *Router) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var req createProjectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	name, nameOK := cleanNameInput(w, "name", req.Name)
	if !nameOK {
		return
	}
	req.Name = name
	team, ok := rt.resolveProjectTeam(w, r, req.TeamID)
	if !ok {
		return
	}

	id, err := randomProjectID()
	if err != nil {
		rt.internalError(w, "api: create project: generate id failed", err)
		return
	}

	p := store.Project{
		ID:        id,
		Name:      req.Name,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	// Nothing may join the project before its team is known.
	release := lockRunKeys()
	defer release()
	if err := rt.projects.SaveProject(r.Context(), p); err != nil {
		rt.internalError(w, "api: create project failed", err, slog.String("id", id))
		return
	}
	if err := rt.organizations.SetProjectOrganization(r.Context(), id, team); err != nil {
		rt.internalError(w, "api: create project: assign team", err, slog.String("project_id", id))
		return
	}
	release()
	p.OrgID = team
	if err := rt.createProjectDefaultEnvironment(r, id); err != nil {
		// Compensate so a failed default environment does not leave a half-made project.
		if derr := rt.projects.DeleteProject(r.Context(), id); derr != nil {
			rt.logger.Warn("api: create project: rollback failed", slog.String("project_id", id), slog.String("error", derr.Error()))
		}
		rt.internalError(w, "api: create project: default environment", err, slog.String("project_id", id))
		return
	}
	writeJSON(w, http.StatusCreated, rt.projectResourceWithDefault(r.Context(), p))
}

// renameProjectRequest is PATCH /api/v1/projects/{id}'s body.
type renameProjectRequest struct {
	Name string `json:"name"`
}

// handleRenameProject renames a project, leaving its id and members alone.
//
// handleRenameProject handles PATCH /api/v1/projects/{id}: it changes the display name only,
// the id and every app filed under the project stay as they are.
func (rt *Router) handleRenameProject(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req renameProjectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	name, nameOK := cleanNameInput(w, "name", req.Name)
	if !nameOK {
		return
	}
	all, err := rt.projects.ListProjects(r.Context())
	if err != nil {
		rt.internalError(w, "api: rename project: list failed", err, slog.String("id", id))
		return
	}
	for _, other := range all {
		if other.ID != id && strings.EqualFold(other.Name, name) {
			writeError(w, http.StatusConflict, "a project with that name already exists")
			return
		}
	}
	switch err := rt.projects.RenameProject(r.Context(), id, name); {
	case errors.Is(err, store.ErrProjectNotFound):
		writeError(w, http.StatusNotFound, "project not found")
		return
	case errors.Is(err, store.ErrReservedProject):
		writeError(w, http.StatusBadRequest, "the global project cannot be renamed")
		return
	case err != nil:
		rt.internalError(w, "api: rename project failed", err, slog.String("id", id))
		return
	}
	p, err := rt.projects.GetProject(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: rename project: reload failed", err, slog.String("id", id))
		return
	}
	writeJSON(w, http.StatusOK, rt.projectResourceWithDefault(r.Context(), p))
}

// handleDeleteProject handles DELETE /api/v1/projects/{id}. By default every
// app and database in it is left running, simply project-less again
// (desired_services.project_id is ON DELETE SET NULL, migrations/0022).
// cascade=true tears them all down first, see deleteWithMembers.
func (rt *Router) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if rt.refuseOrphaningDelete(w, r, "project", id) {
		return
	}
	rt.deleteWithMembers(w, r, "project", func(ctx context.Context) (cascadeScope, error) {
		return rt.projectScope(ctx, id)
	}, func(ctx context.Context, _ cascadeScope) error {
		return rt.deleteProjectAndCanvasPrefs(ctx, id)
	})
}

// deleteProjectAndCanvasPrefs is the one delete path for a project that held user data.
func (rt *Router) deleteProjectAndCanvasPrefs(ctx context.Context, id string) error {
	if err := rt.projects.DeleteProject(ctx, id); err != nil {
		return err
	}
	// Detached so a client disconnect cannot skip the cleanup.
	rt.cleanProjectCanvasPreferences(context.WithoutCancel(ctx), id)
	return nil
}

// cleanProjectCanvasPreferences drops per-user canvas drafts and views of a deleted project; a failure only warns.
func (rt *Router) cleanProjectCanvasPreferences(ctx context.Context, id string) {
	for _, c := range []any{rt.projects, rt.policies, rt.apps, rt.tokens, rt.auditLog} {
		if s, ok := c.(interface {
			DeleteProjectCanvasPreferences(ctx context.Context, projectID string) error
		}); ok {
			if err := s.DeleteProjectCanvasPreferences(ctx, id); err != nil {
				slog.Warn("api: project canvas preference cleanup failed", slog.String("id", id), slog.Any("err", err))
			}
			return
		}
	}
}

// randomProjectID mirrors randomBackupTargetID/randomTokenID exactly:
// 9 random bytes, URL-safe base64, a short type prefix. Duplicated
// rather than shared, the same "different resource, different ID
// space, nothing depends on them being interchangeable" reasoning those
// functions' own doc comments already give each other.
func randomProjectID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate project id: %w", err)
	}
	return "proj_" + base64.RawURLEncoding.EncodeToString(buf), nil
}

// validateProjectID checks a candidate project_id the same way
// validatePlacementTarget checks a candidate node_id: empty is always
// valid ("no project"), a non-empty value must resolve to a real
// project row, so a typo'd or already-deleted project id fails loudly
// here with a 400 rather than silently being written and never shown
// anywhere (a project's own delete leaves this app/database
// project-less via ON DELETE SET NULL, but a *client* handing this
// endpoint a stale or invented id gets a clear rejection instead).
func (rt *Router) validateProjectID(ctx context.Context, projectID string) error {
	if projectID != "" {
		if _, err := rt.projects.GetProject(ctx, projectID); err != nil {
			return err
		}
	}
	return rt.authorizeProjectAssignment(ctx, projectID)
}

// authorizeProjectRef is validateProjectID plus IAM Deny and environment
// visibility for a project a request names; a refusal reads as unknown.
func (rt *Router) authorizeProjectRef(r *http.Request, ability, projectID string) error {
	if err := rt.validateProjectID(r.Context(), projectID); err != nil {
		return err
	}
	if systemDeployFrom(r.Context()) {
		return nil
	}
	denied, err := rt.firstDeniedRef(r, ability, []resourceRef{projectRef(projectID)})
	if err != nil {
		return err
	}
	if denied != nil {
		return store.ErrProjectNotFound
	}
	return nil
}
