package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

const (
	maxAlertRouteName       = 120
	resourcePrefixTeamScope = "team:"
)

type alertRouteStore interface {
	alerting.AlertRouteSource
	GetAlertRoute(ctx context.Context, id string) (*store.AlertRoute, error)
	SaveAlertRoute(ctx context.Context, r store.AlertRoute) error
	DeleteAlertRoute(ctx context.Context, id string) error
	OwnersOfApps(ctx context.Context) (map[string]*store.ResourceOwner, error)
}

type alertRouteResource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Position  int    `json:"position"`
	Enabled   bool   `json:"enabled"`
	Default   bool   `json:"default"`
	Continue  bool   `json:"continue"`
	App       string `json:"app,omitempty"`
	ProjectID string `json:"project_id,omitempty"`
	TeamID    string `json:"team_id,omitempty"`
	Severity  string `json:"severity,omitempty"`
	Kind      string `json:"kind,omitempty"`
	ChannelID string `json:"channel_id"`
	CreatedBy string `json:"created_by,omitempty"`
}

type alertRouteRequest struct {
	Name      string `json:"name"`
	Position  int    `json:"position"`
	Enabled   *bool  `json:"enabled,omitempty"`
	Default   bool   `json:"default"`
	Continue  bool   `json:"continue"`
	App       string `json:"app"`
	ProjectID string `json:"project_id"`
	TeamID    string `json:"team_id"`
	Severity  string `json:"severity"`
	Kind      string `json:"kind"`
	ChannelID string `json:"channel_id"`
}

type alertRoutePreviewEntry struct {
	RouteID     string `json:"route_id"`
	RouteName   string `json:"route_name"`
	ChannelID   string `json:"channel_id"`
	ChannelName string `json:"channel_name,omitempty"`
	Reason      string `json:"reason"`
}

type alertRoutePreview struct {
	Deliver []alertRoutePreviewEntry `json:"deliver"`
	Skipped []alertRoutePreviewEntry `json:"skipped"`
	// InboxOnly is true when no routed channel and no rule channel would receive the alert.
	InboxOnly bool `json:"inbox_only"`
}

func (rt *Router) alertRouting(w http.ResponseWriter) (alertRouteStore, bool) {
	// ref: 63f4d58e7ddf
	s, ok := rt.apps.(alertRouteStore)
	if !ok || rt.notificationChannels == nil {
		writeError(w, http.StatusNotImplemented, "alert routing is not configured on this control plane")
		return nil, false
	}
	return s, true
}

func toAlertRouteResource(r store.AlertRoute) alertRouteResource {
	return alertRouteResource{ID: r.ID, Name: r.Name, Position: r.Position, Enabled: r.Enabled, Default: r.Default, Continue: r.Continue,
		App: r.App, ProjectID: r.ProjectID, TeamID: r.TeamID, Severity: r.Severity, Kind: r.Kind, ChannelID: r.ChannelID, CreatedBy: r.CreatedBy}
}

// canReadAlertRoute hides routes naming an app, project or team the caller cannot read.
func (rt *Router) canReadAlertRoute(ctx context.Context, route store.AlertRoute, abilities []string, policies []store.Policy, scope *resourceScope) (bool, error) {
	switch {
	case route.App != "":
		return scope.authorize(abilities, policies, AbilityRead, resourcePrefixApp, route.App), nil
	case route.ProjectID == "" && route.TeamID == "":
		return true, nil
	case scope.vis.Restricted:
		return false, nil
	}
	return rt.alertScopeAllowed(ctx, route, AbilityRead, abilities, policies, scope)
}

// alertScopeAllowed checks ability on the route's project and team themselves, so an empty one is still guarded.
func (rt *Router) alertScopeAllowed(ctx context.Context, route store.AlertRoute, ability string, abilities []string, policies []store.Policy, scope *resourceScope) (bool, error) {
	allowed := func(resource string, owner store.ResourceOwner) bool {
		held := abilities
		if scope.teams != nil {
			role := scope.teams.roleFor(&owner)
			if role == "" {
				return false
			}
			held = capAbilities(abilities, owner.TeamID, role)
		}
		return authorizeResource(held, policies, ability, resource)
	}
	if route.ProjectID != "" {
		owner := store.ResourceOwner{ProjectID: route.ProjectID}
		if db := rt.teamDB(); scope.teams != nil && db != nil {
			team, err := db.TeamOfProject(ctx, route.ProjectID)
			if errors.Is(err, store.ErrProjectNotFound) {
				return false, nil
			}
			if err != nil {
				return false, err
			}
			owner.TeamID = team
		}
		if !allowed(resourcePrefixProjectScope+route.ProjectID, owner) {
			return false, nil
		}
	}
	if route.TeamID != "" && !allowed(resourcePrefixTeamScope+route.TeamID, store.ResourceOwner{TeamID: route.TeamID}) {
		return false, nil
	}
	return true, nil
}

// manageAlertRoute checks the caller may write everything the route covers. It returns a status of 0 when allowed.
func (rt *Router) manageAlertRoute(r *http.Request, s alertRouteStore, route store.AlertRoute) (int, string, error) {
	abilities, policies, scope, err := rt.callerScope(r)
	if err != nil {
		return 0, "", err
	}
	const denied = "this route covers resources you cannot manage"
	if route.App != "" {
		if !scope.authorize(abilities, policies, AbilityWrite, resourcePrefixApp, route.App) {
			return http.StatusNotFound, "unknown app", nil
		}
		return 0, "", nil
	}
	switch {
	case route.ProjectID == "" && route.TeamID == "":
		// Unscoped routes see node, database and platform alerts, which no app grant covers.
		limited := len(policies) > 0 && !hasAbility(abilities, AbilityRoot)
		if scope.restricted() || limited || !hasAbility(abilities, AbilityWrite) {
			return http.StatusForbidden, denied, nil
		}
	case scope.vis.Restricted:
		return http.StatusForbidden, denied, nil
	}
	if route.ProjectID != "" {
		if err := rt.authorizeProjectAssignment(r.Context(), route.ProjectID); errors.Is(err, store.ErrProjectNotFound) {
			return http.StatusForbidden, denied, nil
		} else if err != nil {
			return 0, "", err
		}
	}
	if route.TeamID != "" && scope.teams != nil &&
		(scope.teams.projectID != "" || !store.TeamRoleAtLeast(scope.teams.roleOfTeam(route.TeamID), store.TeamRoleDeveloper)) {
		return http.StatusForbidden, denied, nil
	}
	ok, err := rt.alertScopeAllowed(r.Context(), route, AbilityWrite, abilities, policies, scope)
	if err != nil {
		return 0, "", err
	}
	if !ok {
		return http.StatusForbidden, denied, nil
	}
	owners, err := s.OwnersOfApps(r.Context())
	if err != nil {
		return 0, "", err
	}
	for app, o := range owners {
		if (route.ProjectID != "" && o.ProjectID != route.ProjectID) || (route.TeamID != "" && o.TeamID != route.TeamID) {
			continue
		}
		if !scope.authorize(abilities, policies, AbilityWrite, resourcePrefixApp, app) {
			return http.StatusForbidden, denied, nil
		}
	}
	return 0, "", nil
}

// buildAlertRoute validates a request, authorizes its scope and channel, and answers the request on failure.
func (rt *Router) buildAlertRoute(w http.ResponseWriter, r *http.Request, s alertRouteStore, req alertRouteRequest) (store.AlertRoute, bool) {
	t := strings.TrimSpace
	route := store.AlertRoute{Name: t(req.Name), Position: req.Position, Enabled: req.Enabled == nil || *req.Enabled, Default: req.Default,
		Continue: req.Continue, App: t(req.App), ProjectID: t(req.ProjectID), TeamID: t(req.TeamID), Severity: t(req.Severity), Kind: t(req.Kind), ChannelID: t(req.ChannelID)}
	fail := func(status int, msg string) (store.AlertRoute, bool) {
		writeError(w, status, msg)
		return route, false
	}
	switch {
	case route.Name == "" || len(route.Name) > maxAlertRouteName:
		return fail(http.StatusBadRequest, "name is required and at most 120 characters")
	case route.ChannelID == "":
		return fail(http.StatusBadRequest, "channel_id is required")
	case route.Severity != "" && route.Severity != alerting.SeverityInfo && route.Severity != alerting.SeverityWarning && route.Severity != alerting.SeverityCritical:
		return fail(http.StatusBadRequest, "severity must be info, warning or critical")
	case route.Default && route.App+route.ProjectID+route.TeamID+route.Severity+route.Kind != "":
		return fail(http.StatusBadRequest, "the default route takes no matchers")
	}
	// An app route is pinned to the app's team, so a same-named app recreated in another team never inherits it.
	if route.App != "" {
		o, err := s.OwnerOfApp(r.Context(), route.App)
		if err != nil {
			rt.internalError(w, "api: alert route: app owner", err)
			return route, false
		}
		if o == nil {
			return fail(http.StatusNotFound, "unknown app")
		}
		route.TeamID = o.TeamID
	}
	status, msg, err := rt.manageAlertRoute(r, s, route)
	if err != nil {
		rt.internalError(w, "api: alert route: authorize", err)
		return route, false
	}
	if status != 0 {
		return fail(status, msg)
	}
	c, err := rt.notificationChannels.GetNotificationChannel(r.Context(), route.ChannelID)
	if errors.Is(err, alerting.ErrNotificationChannelNotFound) {
		return fail(http.StatusBadRequest, "unknown channel_id")
	}
	if err != nil {
		rt.internalError(w, "api: alert route: channel", err)
		return route, false
	}
	if c.ProjectID == "" {
		return route, true
	}
	if err := rt.authorizeProjectAssignment(r.Context(), c.ProjectID); errors.Is(err, store.ErrProjectNotFound) {
		return fail(http.StatusBadRequest, "unknown channel_id")
	} else if err != nil {
		rt.internalError(w, "api: alert route: channel project", err)
		return route, false
	}
	if route.Default {
		return fail(http.StatusBadRequest, "the default route needs a channel that serves every app")
	}
	if route.ProjectID != "" && route.ProjectID != c.ProjectID {
		return fail(http.StatusBadRequest, "unknown channel_id")
	}
	if route.App != "" {
		ok, err := rt.channelServesApp(r.Context(), c, route.App)
		if err != nil {
			rt.internalError(w, "api: alert route: app project", err)
			return route, false
		}
		if !ok {
			return fail(http.StatusBadRequest, "unknown channel_id")
		}
	}
	return route, true
}

func (rt *Router) handleListAlertRoutes(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.alertRouting(w)
	if !ok {
		return
	}
	abilities, policies, scope, err := rt.callerScope(r)
	if err != nil {
		rt.internalError(w, "api: list alert routes: scope", err)
		return
	}
	routes, err := s.ListAlertRoutes(r.Context())
	if err != nil {
		rt.internalError(w, "api: list alert routes", err)
		return
	}
	out := []alertRouteResource{}
	for _, route := range routes {
		ok, err := rt.canReadAlertRoute(r.Context(), route, abilities, policies, scope)
		if err != nil {
			rt.internalError(w, "api: list alert routes: authorize", err)
			return
		}
		if ok {
			out = append(out, toAlertRouteResource(route))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) saveAlertRoute(w http.ResponseWriter, r *http.Request, s alertRouteStore, route store.AlertRoute, status int) {
	if err := s.SaveAlertRoute(r.Context(), route); err != nil {
		rt.internalError(w, "api: save alert route", err)
		return
	}
	writeJSON(w, status, toAlertRouteResource(route))
}

func (rt *Router) handleCreateAlertRoute(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.alertRouting(w)
	if !ok {
		return
	}
	var req alertRouteRequest
	if !decodeReq(w, r, &req) {
		return
	}
	route, ok := rt.buildAlertRoute(w, r, s, req)
	if !ok {
		return
	}
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		rt.internalError(w, "api: create alert route: id", err)
		return
	}
	route.ID, route.CreatedAt, route.CreatedBy = "art_"+hex.EncodeToString(b), time.Now().UTC(), rt.pipelineActor(r)
	rt.saveAlertRoute(w, r, s, route, http.StatusCreated)
}

// manageableAlertRoute loads the route in the path and requires the caller to manage what it already covers.
func (rt *Router) manageableAlertRoute(w http.ResponseWriter, r *http.Request, s alertRouteStore) (*store.AlertRoute, bool) {
	existing, err := s.GetAlertRoute(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrAlertRouteNotFound) {
		writeError(w, http.StatusNotFound, "alert route not found")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: get alert route", err)
		return nil, false
	}
	status, _, err := rt.manageAlertRoute(r, s, *existing)
	if err != nil {
		rt.internalError(w, "api: alert route: authorize", err)
		return nil, false
	}
	if status != 0 {
		writeError(w, http.StatusNotFound, "alert route not found")
		return nil, false
	}
	return existing, true
}

func (rt *Router) handleUpdateAlertRoute(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.alertRouting(w)
	if !ok {
		return
	}
	existing, ok := rt.manageableAlertRoute(w, r, s)
	if !ok {
		return
	}
	var req alertRouteRequest
	if !decodeReq(w, r, &req) {
		return
	}
	route, ok := rt.buildAlertRoute(w, r, s, req)
	if !ok {
		return
	}
	route.ID, route.CreatedAt, route.CreatedBy = existing.ID, existing.CreatedAt, existing.CreatedBy
	rt.saveAlertRoute(w, r, s, route, http.StatusOK)
}

func (rt *Router) handleDeleteAlertRoute(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.alertRouting(w)
	if !ok {
		return
	}
	existing, ok := rt.manageableAlertRoute(w, r, s)
	if !ok {
		return
	}
	if err := s.DeleteAlertRoute(r.Context(), existing.ID); err != nil {
		rt.internalError(w, "api: delete alert route", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handlePreviewAlertRoutes answers who would receive an alert, without sending anything.
func (rt *Router) handlePreviewAlertRoutes(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.alertRouting(w)
	if !ok {
		return
	}
	abilities, policies, scope, err := rt.callerScope(r)
	if err != nil {
		rt.internalError(w, "api: preview alert routes: scope", err)
		return
	}
	q := r.URL.Query()
	app := q.Get("app")
	if app != "" && !scope.authorize(abilities, policies, AbilityRead, resourcePrefixApp, app) {
		writeError(w, http.StatusNotFound, "unknown app")
		return
	}
	rule := alerting.Rule{Severity: q.Get("severity"), Kind: alerting.Kind(q.Get("kind"))}
	if app != "" {
		rule.ResourceID = "service:" + app
	}
	subject, err := alerting.SubjectForRule(r.Context(), s, rule)
	if err != nil {
		rt.internalError(w, "api: preview alert routes: subject", err)
		return
	}
	own := q.Get("rule_channel_id")
	plan, err := alerting.BuildRoutePlan(r.Context(), s, rt.notificationChannels, subject, own, own != "")
	if err != nil {
		rt.internalError(w, "api: preview alert routes", err)
		return
	}
	var readErr error
	entries := func(list []alerting.RouteTarget) []alertRoutePreviewEntry {
		out := []alertRoutePreviewEntry{}
		for _, t := range list {
			ok, err := rt.canReadAlertRoute(r.Context(), t.Route, abilities, policies, scope)
			readErr = errors.Join(readErr, err)
			if ok {
				out = append(out, alertRoutePreviewEntry{RouteID: t.Route.ID, RouteName: t.Route.Name, ChannelID: t.Route.ChannelID, ChannelName: t.Channel.Name, Reason: t.Reason})
			}
		}
		return out
	}
	preview := alertRoutePreview{Deliver: entries(plan.Deliver), Skipped: entries(plan.Skipped), InboxOnly: own == "" && len(plan.Deliver) == 0}
	if readErr != nil {
		rt.internalError(w, "api: preview alert routes: authorize", readErr)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}
