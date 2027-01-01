package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// Both wrap ErrProjectNotFound so every existing caller answers 400.
var (
	errProjectRequired = fmt.Errorf("project_id is required for a team member: %w", store.ErrProjectNotFound)
	errProjectNotOwned = fmt.Errorf("project is outside your teams: %w", store.ErrProjectNotFound)
)

// requestTeamScope returns the gate's scope for r, narrowed by the switcher.
func requestTeamScope(r *http.Request) *teamScope {
	scope, _ := callerTeamScope(r.Context())
	return narrowTeamScope(r, scope)
}

// authorizeProjectAssignment is the team check behind every write that files
// an app or database under a project: the caller needs write in the project's
// team. A tenant may not leave the project empty, since that files the
// resource under the default team.
func (rt *Router) authorizeProjectAssignment(ctx context.Context, projectID string) error {
	scope, ok := callerTeamScope(ctx)
	if !ok || scope == nil {
		return nil
	}
	db := rt.teamDB()
	if db == nil {
		return nil
	}
	if projectID == "" {
		if scope.instance {
			return nil
		}
		return errProjectRequired
	}
	team, err := db.TeamOfProject(ctx, projectID)
	if errors.Is(err, store.ErrProjectNotFound) {
		return errProjectNotOwned
	}
	if err != nil {
		return err
	}
	role := scope.roleFor(&store.ResourceOwner{TeamID: team, ProjectID: projectID})
	if !store.TeamRoleAtLeast(role, store.TeamRoleDeveloper) {
		return errProjectNotOwned
	}
	return nil
}

// defaultProjectFor fills an empty project_id from the switcher's project.
func defaultProjectFor(r *http.Request, projectID string) string {
	if projectID != "" {
		return projectID
	}
	return requestScopeValue(r, scopeProjectHeader, scopeProjectCookie)
}

// defaultEnvironmentFor returns the project's default environment id for a create
// that named no environment, or "" when there is none. A protected default is skipped
// so a create never sidesteps the approval gate. false means a response was written.
func (rt *Router) defaultEnvironmentFor(w http.ResponseWriter, r *http.Request, projectID string) (string, bool) {
	if projectID == "" {
		return "", true
	}
	s, ok := rt.defaultEnvStore()
	if !ok {
		return "", true
	}
	id, err := s.DefaultEnvironmentID(r.Context(), projectID)
	if err != nil {
		rt.internalError(w, "api: resolve default environment", err, slog.String("project_id", projectID))
		return "", false
	}
	if id == "" {
		return "", true
	}
	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusBadRequest, "unknown environment_id"), environmentRef(id)) {
		return "", false
	}
	if env, err := rt.environments.GetEnvironment(r.Context(), id); err != nil || env.Protected {
		return "", true
	}
	return id, true
}

// mayMoveProjectBetweenTeams requires admin on both teams, and instance root
// when the default team is on either side. It returns the source team checked
// and the audit actor (the user, or the token id for a root token without one).
func (rt *Router) mayMoveProjectBetweenTeams(w http.ResponseWriter, r *http.Request, projectID, dest string) (src, actor string, ok bool) {
	if dest == "" {
		dest = store.DefaultTeamID
	}
	src = store.DefaultTeamID
	if db := rt.teamDB(); db != nil {
		team, err := db.TeamOfProject(r.Context(), projectID)
		if errors.Is(err, store.ErrProjectNotFound) {
			writeError(w, http.StatusNotFound, "project not found")
			return "", "", false
		}
		if err != nil {
			rt.internalError(w, "api: move project: source team", err)
			return "", "", false
		}
		src = team
	}
	if scope, ok := callerTeamScope(r.Context()); ok && scope != nil && scope.projectID != "" {
		writeError(w, http.StatusForbidden, "a project scoped token cannot move projects")
		return "", "", false
	}
	_, principalID, _, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: move project: principal", err)
		return "", "", false
	}
	for _, team := range []string{src, dest} {
		caller, err := rt.resolveTeamCaller(r, team)
		if err != nil {
			rt.internalError(w, "api: move project: caller", err)
			return "", "", false
		}
		if !caller.canManage(team) || (caller.userID == "" && !caller.root) {
			writeError(w, http.StatusForbidden, "moving a project between teams needs admin in both teams, and instance root for the default team")
			return "", "", false
		}
		if actor = caller.userID; actor == "" {
			actor = principalID
		}
	}
	return src, actor, true
}

// refuseOrphaningDelete stops a team member's non-cascading delete that would
// leave a team's apps project-less, which files them under the default team.
// Instance admins keep the old detach behavior.
func (rt *Router) refuseOrphaningDelete(w http.ResponseWriter, r *http.Request, kind, id string) bool {
	if r.URL.Query().Get("cascade") == "true" {
		return false
	}
	if scope, ok := callerTeamScope(r.Context()); !ok || scope == nil {
		return false
	}
	var sc cascadeScope
	var err error
	switch kind {
	case "project":
		db := rt.teamDB()
		if db == nil {
			return false
		}
		team, terr := db.TeamOfProject(r.Context(), id)
		if errors.Is(terr, store.ErrProjectNotFound) || (terr == nil && team == store.DefaultTeamID) {
			return false
		}
		if terr != nil {
			rt.internalError(w, "api: delete project: team", terr)
			return true
		}
		sc, err = rt.projectScope(r.Context(), id)
	case "organization":
		sc, err = rt.organizationScope(r.Context(), id)
	}
	if err != nil {
		rt.internalError(w, "api: delete "+kind+": members", err)
		return true
	}
	if len(sc.services) == 0 && len(sc.databases) == 0 && len(sc.siteGroups) == 0 && (kind == "project" || len(sc.projects) == 0) {
		return false
	}
	writeError(w, http.StatusConflict, "this "+kind+" still holds apps or databases of a team; delete with cascade=true, or move them first")
	return true
}

// filterProjects keeps the projects the caller's teams own.
func (rt *Router) filterProjects(r *http.Request, projects []store.Project) ([]store.Project, error) {
	scope := requestTeamScope(r)
	if scope == nil {
		return projects, nil
	}
	db := rt.teamDB()
	if db == nil {
		return projects, nil
	}
	teams, err := db.ProjectTeams(r.Context())
	if err != nil {
		return nil, err
	}
	out := projects[:0:0]
	for _, p := range projects {
		if scope.allowsProject(teams[p.ID], p.ID) {
			out = append(out, p)
		}
	}
	return out, nil
}

// visibleOrganization reports whether the caller sees a team.
func visibleOrganization(r *http.Request, id string) bool {
	return requestTeamScope(r).allowsTeam(id)
}

// requestVisibility resolves the caller's environment visibility.
func (rt *Router) requestVisibility(r *http.Request) (store.Visibility, error) {
	if m := projectAccessFrom(r.Context()); m != nil && m.caller.visLoaded {
		return m.caller.vis, nil
	}
	principalType, principalID, _, err := rt.callerPrincipal(r)
	if err != nil {
		return store.Visibility{}, err
	}
	return rt.principalVisibility(r.Context(), principalType, principalID)
}

// grantedProjects lists the projects a restricted caller may see: owners of a
// granted environment, or holders of an app or database in one. A missing
// store yields fewer projects, never more.
func (rt *Router) grantedProjects(ctx context.Context, vis store.Visibility) (map[string]bool, error) {
	out := map[string]bool{}
	if len(vis.EnvironmentIDs) == 0 || rt.environments == nil {
		return out, nil
	}
	ids := make([]string, 0, len(vis.EnvironmentIDs))
	for id, ok := range vis.EnvironmentIDs {
		if ok {
			ids = append(ids, id)
		}
	}
	envs, err := rt.environments.GetEnvironmentsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, e := range envs {
		if e.Scope != store.EnvironmentScopeGlobal && e.ProjectID != store.GlobalProjectID && e.ProjectID != "" {
			out[e.ProjectID] = true
		}
	}
	acc, teams := rt.accessDB(), rt.teamDB()
	if acc == nil || teams == nil {
		return out, nil
	}
	for _, pair := range []struct {
		envs   func(context.Context) (map[string]*store.EnvironmentRef, error)
		owners func(context.Context) (map[string]*store.ResourceOwner, error)
	}{{acc.EnvironmentsOfApps, teams.OwnersOfApps}, {acc.EnvironmentsOfDatabases, teams.OwnersOfDatabases}} {
		envOf, err := pair.envs(ctx)
		if err != nil {
			return nil, err
		}
		owners, err := pair.owners(ctx)
		if err != nil {
			return nil, err
		}
		for name, env := range envOf {
			if env == nil || !vis.EnvironmentIDs[env.ID] {
				continue
			}
			if o := owners[name]; o != nil && o.ProjectID != "" && o.ProjectID != store.GlobalProjectID {
				out[o.ProjectID] = true
			}
		}
	}
	return out, nil
}

// keepGrantedProjects narrows a project list for a restricted caller.
func (rt *Router) keepGrantedProjects(ctx context.Context, vis store.Visibility, projects []store.Project) ([]store.Project, error) {
	if !vis.Restricted {
		return projects, nil
	}
	granted, err := rt.grantedProjects(ctx, vis)
	if err != nil {
		return nil, err
	}
	out := projects[:0:0]
	for _, p := range projects {
		if granted[p.ID] {
			out = append(out, p)
		}
	}
	return out, nil
}

// visibleDefaultEnvironment blanks a default environment the caller is not granted.
func visibleDefaultEnvironment(vis store.Visibility, id string) string {
	if vis.Restricted && !vis.EnvironmentIDs[id] {
		return ""
	}
	return id
}
