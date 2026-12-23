package api

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/store"
)

// Saved templates are team owned, so tenants may call these. Each one filters by the caller's scope.
func init() {
	// ref: 3a47344ef447
	tenantRoutes["GET /api/v1/templates/custom"] = true
	tenantRoutes["DELETE /api/v1/templates/custom/{id}"] = true
	tenantRoutes["GET /api/v1/service-templates/{id}"] = true
}

// customTemplateVisible reports whether the caller's team scope reaches t.
// An empty team is the default team, so tenants never see legacy rows.
func customTemplateVisible(ctx context.Context, t store.CustomTemplate) bool {
	return customTemplateRole(ctx, t) != ""
}

// customTemplateRole is the caller's role for t, "" when out of scope. An
// ungated context is closed; a nil scope (root) is owner.
func customTemplateRole(ctx context.Context, t store.CustomTemplate) string {
	scope, ok := callerTeamScope(ctx)
	if !ok {
		return ""
	}
	if scope == nil {
		return store.TeamRoleOwner
	}
	team := t.TeamID
	if team == "" {
		team = store.DefaultTeamID
	}
	return scope.roleFor(&store.ResourceOwner{TeamID: team, ProjectID: t.SourceProjectID})
}

// appTemplateOwner is the team and project of the app a template is saved
// from. A lookup failure is returned so the save fails instead of misfiling.
func (rt *Router) appTemplateOwner(ctx context.Context, name string) (store.ResourceOwner, error) {
	owner := store.ResourceOwner{TeamID: store.DefaultTeamID}
	db := rt.teamDB()
	if db == nil {
		return owner, nil
	}
	o, err := db.OwnerOfApp(ctx, name)
	if err != nil {
		return owner, fmt.Errorf("owner of app %q: %w", name, err)
	}
	if o == nil {
		return owner, nil
	}
	if o.TeamID != "" {
		owner.TeamID = o.TeamID
	}
	owner.ProjectID = o.ProjectID
	return owner, nil
}

// projectTemplateTeam is the team of the project a template is saved from.
func (rt *Router) projectTemplateTeam(ctx context.Context, projectID string) (string, error) {
	db := rt.teamDB()
	if db == nil {
		return store.DefaultTeamID, nil
	}
	team, err := db.TeamOfProject(ctx, projectID)
	if err != nil {
		return "", fmt.Errorf("team of project %q: %w", projectID, err)
	}
	if team == "" {
		return store.DefaultTeamID, nil
	}
	return team, nil
}
