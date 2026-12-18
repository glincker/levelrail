package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// projectGroupStore is the slice of the store the group routes need.
type projectGroupStore interface {
	ListProjectGroups(ctx context.Context, projectID string) ([]store.ProjectGroup, error)
	GetProjectGroup(ctx context.Context, projectID, groupID string) (store.ProjectGroup, error)
	CreateProjectGroup(ctx context.Context, projectID, id, name, now string, maxGroups int) (store.ProjectGroup, error)
	UpdateProjectGroup(ctx context.Context, projectID, groupID string, name *string, position *int, now string) (store.ProjectGroup, error)
	DeleteProjectGroup(ctx context.Context, projectID, groupID string, basis []store.ProjectGroupMember) error
	SetProjectGroupMembers(ctx context.Context, projectID, groupID string, members, basis []store.ProjectGroupMember, now string) (store.ProjectGroup, error)
}

type projectGroupMemberResource struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

type projectGroupResource struct {
	ID       string                       `json:"id"`
	Name     string                       `json:"name"`
	Position int                          `json:"position"`
	Members  []projectGroupMemberResource `json:"members"`
}

type projectGroupListResponse struct {
	Groups []projectGroupResource `json:"groups"`
}

type createProjectGroupRequest struct {
	Name string `json:"name"`
}

type updateProjectGroupRequest struct {
	Name     *string `json:"name,omitempty"`
	Position *int    `json:"position,omitempty"`
}

type setProjectGroupMembersRequest struct {
	Members []projectGroupMemberResource `json:"members"`
}

func (rt *Router) projectGroupDB() projectGroupStore {
	// ref: 628912b35b68
	if s, ok := rt.projects.(projectGroupStore); ok {
		return s
	}
	return nil
}

func (rt *Router) projectGroupLimit(ctx context.Context, key string) int {
	if rt.runtimeSettings == nil {
		return runtimesettings.ClampLimit(key, 0)
	}
	return rt.runtimeSettings.Limit(ctx, key)
}

// projectGroupProject 404s a project that is unknown or closed to the caller, so a denial is not an existence oracle.
func (rt *Router) projectGroupProject(w http.ResponseWriter, r *http.Request) (projectGroupStore, string, bool) {
	db := rt.projectGroupDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "project groups are not available on this server")
		return nil, "", false
	}
	id := r.PathValue("id")
	ability := AbilityRead
	if r.Method != http.MethodGet {
		ability = AbilityWrite
	}
	if !rt.authorizeRefs(w, r, ability, notFoundAs(http.StatusNotFound, "project not found"), projectRef(id)) {
		return nil, "", false
	}
	if _, err := rt.projects.GetProject(r.Context(), id); errors.Is(err, store.ErrProjectNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return nil, "", false
	} else if err != nil {
		rt.internalError(w, "api: project groups: load project failed", err, slog.String("id", id))
		return nil, "", false
	}
	return db, id, true
}

// projectGroupVisibility answers whether the caller may read a member, with the same filters the topology uses.
func (rt *Router) projectGroupVisibility(r *http.Request) (func(store.ProjectGroupMember) bool, error) {
	canSeeApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		return nil, err
	}
	canSeeDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		return nil, err
	}
	return func(m store.ProjectGroupMember) bool {
		if m.Kind == store.ProjectGroupKindApp {
			return canSeeApp(m.Name)
		}
		return m.Kind == store.ProjectGroupKindDatabase && canSeeDB(m.Name)
	}, nil
}

func toProjectGroupResource(g store.ProjectGroup, visible func(store.ProjectGroupMember) bool) projectGroupResource {
	out := projectGroupResource{ID: g.ID, Name: g.Name, Position: g.Position, Members: []projectGroupMemberResource{}}
	for _, m := range g.Members {
		if visible(m) {
			out.Members = append(out.Members, projectGroupMemberResource{Kind: m.Kind, Name: m.Name})
		}
	}
	return out
}

func (rt *Router) writeProjectGroup(w http.ResponseWriter, r *http.Request, status int, g store.ProjectGroup) {
	visible, err := rt.projectGroupVisibility(r)
	if err != nil {
		rt.internalError(w, "api: project groups: visibility", err)
		return
	}
	writeJSON(w, status, toProjectGroupResource(g, visible))
}

// cleanProjectGroupName applies the shared name rules plus the runtime length cap, answering 400 itself.
func (rt *Router) cleanProjectGroupName(w http.ResponseWriter, r *http.Request, raw string) (string, bool) {
	name, ok := cleanNameInput(w, "name", raw)
	if !ok {
		return "", false
	}
	if utf8.RuneCountInString(name) > rt.projectGroupLimit(r.Context(), runtimesettings.KeyProjectGroupNameMaxLength) {
		writeError(w, http.StatusBadRequest, "name is too long")
		return "", false
	}
	return name, true
}

func decodeProjectGroupBody[T any](w http.ResponseWriter, r *http.Request, dst *T) bool {
	v, ok := decodeJSON[T](w, r, maxDecodeBodyBytes, decodeStrict(), decodeSingle(), decodeMessage(msgInvalidRequestBody))
	if ok {
		*dst = v
	}
	return ok
}

func (rt *Router) projectGroupStoreError(w http.ResponseWriter, err error, groupID string) {
	var member *store.ProjectGroupMemberError
	switch {
	case errors.Is(err, store.ErrProjectGroupNotFound):
		writeError(w, http.StatusNotFound, "group not found")
	case errors.Is(err, store.ErrProjectGroupNameTaken):
		writeError(w, http.StatusConflict, "a group with that name already exists in this project")
	case errors.Is(err, store.ErrProjectGroupLimit):
		writeError(w, http.StatusConflict, "this project has the most groups allowed, delete one first")
	case errors.Is(err, store.ErrProjectNotFound):
		writeError(w, http.StatusNotFound, "project not found")
	case errors.Is(err, store.ErrProjectGroupChanged):
		writeError(w, http.StatusConflict, "the group changed while you were editing it, reload and try again")
	case errors.As(err, &member):
		writeError(w, http.StatusUnprocessableEntity, member.Kind+" "+member.Name+" is not in this project")
	default:
		rt.internalError(w, "api: project group failed", err, slog.String("group", groupID))
	}
}

// handleListProjectGroups returns the project's groups in order; members the caller cannot read are left out.
func (rt *Router) handleListProjectGroups(w http.ResponseWriter, r *http.Request) {
	db, projectID, ok := rt.projectGroupProject(w, r)
	if !ok {
		return
	}
	groups, err := db.ListProjectGroups(r.Context(), projectID)
	if err != nil {
		rt.internalError(w, "api: list project groups failed", err, slog.String("id", projectID))
		return
	}
	visible, err := rt.projectGroupVisibility(r)
	if err != nil {
		rt.internalError(w, "api: project groups: visibility", err)
		return
	}
	out := projectGroupListResponse{Groups: make([]projectGroupResource, 0, len(groups))}
	for _, g := range groups {
		out.Groups = append(out.Groups, toProjectGroupResource(g, visible))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleCreateProjectGroup appends a new, empty group at the end of the project's list.
func (rt *Router) handleCreateProjectGroup(w http.ResponseWriter, r *http.Request) {
	db, projectID, ok := rt.projectGroupProject(w, r)
	if !ok {
		return
	}
	var req createProjectGroupRequest
	if !decodeProjectGroupBody(w, r, &req) {
		return
	}
	name, ok := rt.cleanProjectGroupName(w, r, req.Name)
	if !ok {
		return
	}
	id, err := randomProjectGroupID()
	if err != nil {
		rt.internalError(w, "api: create project group: generate id failed", err)
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	g, err := db.CreateProjectGroup(r.Context(), projectID, id, name, now, rt.projectGroupLimit(r.Context(), runtimesettings.KeyProjectGroupsMax))
	if err != nil {
		rt.projectGroupStoreError(w, err, id)
		return
	}
	rt.writeProjectGroup(w, r, http.StatusCreated, g)
}

// handleUpdateProjectGroup renames a group and or moves it to a new position.
func (rt *Router) handleUpdateProjectGroup(w http.ResponseWriter, r *http.Request) {
	db, projectID, ok := rt.projectGroupProject(w, r)
	if !ok {
		return
	}
	groupID := r.PathValue("groupId")
	var req updateProjectGroupRequest
	if !decodeProjectGroupBody(w, r, &req) {
		return
	}
	if req.Name == nil && req.Position == nil {
		writeError(w, http.StatusBadRequest, "send name, position or both")
		return
	}
	if req.Position != nil && *req.Position < 0 {
		writeError(w, http.StatusBadRequest, "position must be 0 or more")
		return
	}
	if req.Name != nil {
		name, ok := rt.cleanProjectGroupName(w, r, *req.Name)
		if !ok {
			return
		}
		req.Name = &name
	}
	g, err := db.UpdateProjectGroup(r.Context(), projectID, groupID, req.Name, req.Position, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		rt.projectGroupStoreError(w, err, groupID)
		return
	}
	rt.writeProjectGroup(w, r, http.StatusOK, g)
}

// handleDeleteProjectGroup removes the folder; its apps and databases are kept and become ungrouped.
func (rt *Router) handleDeleteProjectGroup(w http.ResponseWriter, r *http.Request) {
	db, projectID, ok := rt.projectGroupProject(w, r)
	if !ok {
		return
	}
	groupID := r.PathValue("groupId")
	caller, err := rt.newRefCaller(r)
	if err != nil {
		rt.internalError(w, "api: project groups: resolve caller", err)
		return
	}
	// A retry covers a writer filing a member between the check and the delete.
	for range projectGroupRetries {
		cur, err := db.GetProjectGroup(r.Context(), projectID, groupID)
		if err != nil {
			rt.projectGroupStoreError(w, err, groupID)
			return
		}
		visible, hidden, err := rt.projectGroupDeleteBlockers(r.Context(), caller, cur.Members)
		if err != nil {
			rt.internalError(w, "api: project groups: authorize member", err)
			return
		}
		if visible > 0 {
			writeError(w, http.StatusConflict, fmt.Sprintf("this group still holds %d members you cannot change, ask someone with access to move them first", visible))
			return
		}
		if hidden {
			// No count or wording that would reveal members the caller cannot see.
			writeError(w, http.StatusConflict, "this group cannot be deleted, ask a project admin")
			return
		}
		err = db.DeleteProjectGroup(r.Context(), projectID, groupID, cur.Members)
		if errors.Is(err, store.ErrProjectGroupChanged) {
			continue
		}
		if err != nil {
			rt.projectGroupStoreError(w, err, groupID)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	rt.projectGroupStoreError(w, store.ErrProjectGroupChanged, groupID)
}

// projectGroupDeleteBlockers counts members the caller can see but not write, and reports whether any
// member is neither readable nor writable.
func (rt *Router) projectGroupDeleteBlockers(ctx context.Context, caller *refCaller, members []store.ProjectGroupMember) (int, bool, error) {
	visible, hidden := 0, false
	for _, m := range members {
		ok, err := rt.projectGroupMemberAllowed(ctx, caller, m.Kind, m.Name, AbilityWrite)
		if err != nil {
			return 0, false, err
		}
		if ok {
			continue
		}
		canRead, err := rt.projectGroupMemberAllowed(ctx, caller, m.Kind, m.Name, AbilityRead)
		if err != nil {
			return 0, false, err
		}
		if canRead {
			visible++
		} else {
			hidden = true
		}
	}
	return visible, hidden, nil
}

// handleSetProjectGroupMembers replaces the group's ordered member list. Adding or removing a member needs
// write on it; members the caller cannot write stay where they are, so a viewer never drops what it cannot see.
func (rt *Router) handleSetProjectGroupMembers(w http.ResponseWriter, r *http.Request) {
	db, projectID, ok := rt.projectGroupProject(w, r)
	if !ok {
		return
	}
	groupID := r.PathValue("groupId")
	var req setProjectGroupMembersRequest
	if !decodeProjectGroupBody(w, r, &req) {
		return
	}
	if len(req.Members) > rt.projectGroupLimit(r.Context(), runtimesettings.KeyProjectGroupMembersMax) {
		writeError(w, http.StatusBadRequest, "too many members for one group")
		return
	}
	key := func(kind, name string) string { return kind + "/" + name }
	seen := map[string]bool{}
	for _, m := range req.Members {
		if m.Kind != store.ProjectGroupKindApp && m.Kind != store.ProjectGroupKindDatabase {
			writeError(w, http.StatusBadRequest, "member kind must be app or database")
			return
		}
		if m.Name == "" {
			writeError(w, http.StatusBadRequest, "member name is required")
			return
		}
		if seen[key(m.Kind, m.Name)] {
			writeError(w, http.StatusBadRequest, "a member is listed twice")
			return
		}
		seen[key(m.Kind, m.Name)] = true
	}
	caller, err := rt.newRefCaller(r)
	if err != nil {
		rt.internalError(w, "api: project groups: resolve caller", err)
		return
	}
	// A retry covers a writer filing a member between the read and the transaction.
	for range projectGroupRetries {
		cur, err := db.GetProjectGroup(r.Context(), projectID, groupID)
		if err != nil {
			rt.projectGroupStoreError(w, err, groupID)
			return
		}
		inGroup := map[string]bool{}
		for _, m := range cur.Members {
			inGroup[key(m.Kind, m.Name)] = true
		}
		members := make([]store.ProjectGroupMember, 0, len(req.Members)+len(cur.Members))
		for _, m := range req.Members {
			ability := AbilityWrite
			if inGroup[key(m.Kind, m.Name)] {
				ability = AbilityRead
			}
			ok, err := rt.projectGroupMemberAllowed(r.Context(), caller, m.Kind, m.Name, ability)
			if err != nil {
				rt.internalError(w, "api: project groups: authorize member", err)
				return
			}
			if !ok {
				// Same answer as a missing resource, so a refusal never confirms a hidden name.
				writeError(w, http.StatusUnprocessableEntity, m.Kind+" "+m.Name+" is not in this project")
				return
			}
			members = append(members, store.ProjectGroupMember{Kind: m.Kind, Name: m.Name})
		}
		for idx, m := range cur.Members {
			if seen[key(m.Kind, m.Name)] {
				continue
			}
			ok, err := rt.projectGroupMemberAllowed(r.Context(), caller, m.Kind, m.Name, AbilityWrite)
			if err != nil {
				rt.internalError(w, "api: project groups: authorize member", err)
				return
			}
			if !ok {
				// Kept members return to their old slot so a save never reshuffles what the caller cannot touch.
				members = insertKept(members, min(idx, len(members)), store.ProjectGroupMember{Kind: m.Kind, Name: m.Name})
			}
		}
		if len(members) > rt.projectGroupLimit(r.Context(), runtimesettings.KeyProjectGroupMembersMax) {
			writeError(w, http.StatusBadRequest, "too many members for one group")
			return
		}
		g, err := db.SetProjectGroupMembers(r.Context(), projectID, groupID, members, cur.Members, time.Now().UTC().Format(time.RFC3339))
		if errors.Is(err, store.ErrProjectGroupChanged) {
			continue
		}
		if err != nil {
			rt.projectGroupStoreError(w, err, groupID)
			return
		}
		rt.writeProjectGroup(w, r, http.StatusOK, g)
		return
	}
	rt.projectGroupStoreError(w, store.ErrProjectGroupChanged, groupID)
}

// projectGroupRetries bounds how often a handler re-plans after a concurrent member change.
const projectGroupRetries = 3

func insertKept(list []store.ProjectGroupMember, at int, m store.ProjectGroupMember) []store.ProjectGroupMember {
	list = append(list, store.ProjectGroupMember{})
	copy(list[at+1:], list[at:])
	list[at] = m
	return list
}

func (rt *Router) projectGroupMemberAllowed(ctx context.Context, caller *refCaller, kind, name, ability string) (bool, error) {
	ref := appRef(name)
	if kind == store.ProjectGroupKindDatabase {
		ref = databaseRef(name)
	}
	return rt.refAllowed(ctx, caller, ability, ref)
}

// randomProjectGroupID mirrors randomProjectID.
func randomProjectGroupID() (string, error) {
	id, err := randomProjectID()
	if err != nil {
		return "", err
	}
	return "grp_" + id[len("proj_"):], nil
}
