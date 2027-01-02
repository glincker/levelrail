package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// cascadeScope is everything a delete of an environment, project or
// organization takes with it.
type cascadeScope struct {
	services     []store.DesiredService
	databases    []store.DesiredDatabase
	environments []string
	projects     []string
	// siteGroups are apps of the project with no service left that still own static sites.
	siteGroups []store.App
}

// cascadeResponse reports how far a cascading delete got. The container
// itself is deleted last, so when Failed is non-empty it still exists and the
// same request resumes where this one stopped.
type cascadeResponse struct {
	Status           string           `json:"status"`
	DeletedApps      []string         `json:"deleted_apps"`
	DeletedDatabases []string         `json:"deleted_databases"`
	TeardownPending  []string         `json:"teardown_pending,omitempty"`
	Failed           []cascadeFailure `json:"failed,omitempty"`
	// Cleanup reports what ?cleanup= removed or kept outside the deleted apps.
	Cleanup []removalResult `json:"cleanup,omitempty"`
}

type cascadeFailure struct {
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Error string `json:"error"`
}

const (
	cascadeStatusDeleted = "deleted"
	cascadeStatusPartial = "partial"
)

func (rt *Router) environmentScope(ctx context.Context, envID string) (cascadeScope, error) {
	svcs, err := rt.apps.ListDesiredServicesByEnvironment(ctx, envID)
	if err != nil {
		return cascadeScope{}, fmt.Errorf("list apps in environment: %w", err)
	}
	return cascadeScope{services: svcs, environments: []string{envID}}, nil
}

func (rt *Router) projectScope(ctx context.Context, projectID string) (cascadeScope, error) {
	scope := cascadeScope{projects: []string{projectID}}
	svcs, err := rt.apps.ListDesiredServicesByProject(ctx, projectID)
	if err != nil {
		return scope, fmt.Errorf("list apps in project: %w", err)
	}
	scope.services = svcs
	if scope.databases, err = rt.databases.ListDesiredDatabasesByProject(ctx, projectID); err != nil {
		return scope, fmt.Errorf("list databases in project: %w", err)
	}
	if scope.siteGroups, err = rt.projectSiteGroups(ctx, projectID); err != nil {
		return scope, err
	}
	envs, err := rt.environments.ListEnvironmentsByProject(ctx, projectID)
	if err != nil {
		return scope, fmt.Errorf("list environments in project: %w", err)
	}
	for _, e := range envs {
		es, err := rt.environmentScope(ctx, e.ID)
		if err != nil {
			return scope, err
		}
		scope.environments = append(scope.environments, e.ID)
		scope.services = append(scope.services, es.services...)
	}
	return scope, nil
}

// projectSiteGroups lists the project's apps that hold only static sites; no service row names them.
func (rt *Router) projectSiteGroups(ctx context.Context, projectID string) ([]store.App, error) {
	if rt.appGroups == nil || rt.staticSites == nil {
		return nil, nil
	}
	apps, err := rt.appGroups.ListApps(ctx)
	if err != nil {
		return nil, fmt.Errorf("list app groups in project: %w", err)
	}
	var out []store.App
	for _, app := range apps {
		if app.ProjectID != projectID {
			continue
		}
		members, err := rt.appGroups.ListServicesByApp(ctx, app.ID)
		if err != nil {
			return nil, fmt.Errorf("list services of app group %q: %w", app.Name, err)
		}
		if len(members) > 0 {
			continue
		}
		sites, err := rt.ownedStaticSites(ctx, app.ID)
		if err != nil {
			return nil, err
		}
		if len(sites) > 0 {
			out = append(out, app)
		}
	}
	return out, nil
}

// deleteSiteGroup removes the static sites of an app group and then the group, with the access checks
// of a direct site delete. All sites are checked before the first one goes.
func (rt *Router) deleteSiteGroup(r *http.Request, app store.App) error {
	ctx := r.Context()
	defer lockAppName(app.Name)()
	members, err := rt.appGroups.ListServicesByApp(ctx, app.ID)
	if err != nil {
		return fmt.Errorf("list services: %w", err)
	}
	if len(members) > 0 {
		return errors.New("a service was added to this app, retry")
	}
	names, denied, err := rt.deniedOwnedSite(r, app.ID)
	if err != nil {
		return err
	}
	if denied != "" {
		return errors.New(deniedSiteMessage(denied))
	}
	for _, name := range names {
		if err := rt.removeStaticSite(ctx, name); err != nil {
			return err
		}
	}
	rt.dropEmptySiteGroup(ctx, app.ID)
	return nil
}

func (rt *Router) organizationScope(ctx context.Context, orgID string) (cascadeScope, error) {
	var scope cascadeScope
	projects, err := rt.projects.ListProjects(ctx)
	if err != nil {
		return scope, fmt.Errorf("list projects: %w", err)
	}
	for _, p := range projects {
		if p.OrgID != orgID {
			continue
		}
		ps, err := rt.projectScope(ctx, p.ID)
		if err != nil {
			return scope, err
		}
		scope.services = append(scope.services, ps.services...)
		scope.databases = append(scope.databases, ps.databases...)
		scope.environments = append(scope.environments, ps.environments...)
		scope.projects = append(scope.projects, ps.projects...)
		scope.siteGroups = append(scope.siteGroups, ps.siteGroups...)
	}
	return scope, nil
}

func (s cascadeScope) deduped() cascadeScope {
	seenSvc := map[string]bool{}
	svcs := s.services[:0:0]
	for _, svc := range s.services {
		if !seenSvc[svc.Name] {
			seenSvc[svc.Name] = true
			svcs = append(svcs, svc)
		}
	}
	seenDB := map[string]bool{}
	dbs := s.databases[:0:0]
	for _, d := range s.databases {
		if !seenDB[d.Name] {
			seenDB[d.Name] = true
			dbs = append(dbs, d)
		}
	}
	s.services, s.databases = svcs, dbs
	return s
}

// tearDownScope deletes every app and database in scope. Apps go first so a
// database in scope that only they used is free to go. A database an app
// outside the scope still uses is kept and reported, never broken.
func (rt *Router) tearDownScope(r *http.Request, scope cascadeScope, cleanupKinds []string) cascadeResponse {
	ctx := r.Context()
	resp := cascadeResponse{DeletedApps: []string{}, DeletedDatabases: []string{}}
	inScope := make(map[string]bool, len(scope.services))
	for _, svc := range scope.services {
		inScope[svc.Name] = true
	}
	var cleanups []*appCleanup
	for _, svc := range scope.services {
		var cleanup *appCleanup
		// The gate runs under the app lock with the same checks a direct delete needs; a blocked app is skipped, so the parent stays.
		teardownErr, err := rt.deleteAppGuarded(withWholeAppDelete(ctx), svc.Name, func(cur store.DesiredService) error {
			if reason := rt.cascadeAppBlock(r, cur); reason != "" {
				return errors.New(reason)
			}
			denied, err := rt.siteDeniedWithServices(r, cur.AppID, inScope)
			if err != nil {
				return err
			}
			if denied != "" {
				return errors.New(deniedSiteMessage(denied))
			}
			// Last, so an app that is refused is never even looked at.
			cleanup = rt.prepareAppCleanup(r, cur, cleanupKinds)
			return nil
		})
		switch {
		case errors.Is(err, store.ErrServiceNotFound):
			continue
		case err != nil:
			resp.Failed = append(resp.Failed, cascadeFailure{Kind: "app", Name: svc.Name, Error: err.Error()})
			// A kept app still uses its databases, so they must survive too.
			delete(inScope, svc.Name)
			continue
		}
		resp.DeletedApps = append(resp.DeletedApps, svc.Name)
		cleanups = append(cleanups, cleanup)
		if teardownErr != nil {
			resp.TeardownPending = append(resp.TeardownPending, svc.Name)
		}
	}
	for _, app := range scope.siteGroups {
		if err := rt.deleteSiteGroup(r, app); err != nil {
			resp.Failed = append(resp.Failed, cascadeFailure{Kind: "app", Name: app.Name, Error: err.Error()})
			continue
		}
		resp.DeletedApps = append(resp.DeletedApps, app.Name)
	}
	for _, d := range rt.childrenFirst(ctx, scope.databases) {
		if err := rt.cascadeDeleteDatabase(ctx, d, inScope); err != nil {
			resp.Failed = append(resp.Failed, cascadeFailure{Kind: "database", Name: d.Name, Error: err.Error()})
			continue
		}
		resp.DeletedDatabases = append(resp.DeletedDatabases, d.Name)
	}
	rt.nudgeReconciler()
	resp.Cleanup = rt.runAppCleanups(r, cleanups...)
	resp.Status = cascadeStatusDeleted
	if len(resp.Failed) > 0 {
		resp.Status = cascadeStatusPartial
	}
	return resp
}

// cascadeDeleteDatabase deletes one database of the scope under its name lock, so a
// same-name create can neither be deleted here nor lose its credentials to the erase.
func (rt *Router) cascadeDeleteDatabase(ctx context.Context, d store.DesiredDatabase, inScope map[string]bool) error {
	defer lockAppName(d.Name)()
	cur, err := rt.databases.GetDesiredDatabase(ctx, d.Name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		// Another delete finished first and owns the cleanup.
		return nil
	}
	if err != nil {
		return fmt.Errorf("load database: %w", err)
	}
	if cur.InstanceID != d.InstanceID {
		return errors.New("the database was replaced while deleting, try again")
	}
	if outside := rt.databaseUsersOutside(ctx, d.Name, inScope); len(outside) > 0 {
		return errors.New("still used by apps outside this scope: " + strings.Join(outside, ", "))
	}
	if err := rt.databases.DeleteDesiredDatabase(ctx, d.Name); err != nil && (!errors.Is(err, store.ErrDatabaseNotFound) || rt.databaseStillExists(ctx, d.Name)) {
		if isBranchBlock(err) {
			return errors.New(branchBlockMessage(err))
		}
		return err
	}
	if err := rt.eraseDatabaseCredentials(context.WithoutCancel(ctx), d.Name); err != nil {
		rt.logger.Error("api: cascade delete: erase credentials failed", slog.String("error", err.Error()), slog.String("name", d.Name))
	}
	rt.teardownDatabaseContainer(d.Name, cur.NodeID)
	return nil
}

// cascadeAppBlock returns why a direct delete of svc would be refused (app
// protection, protected environment, approval hold), or "" when it may go.
// A failed lookup blocks, so a store hiccup never lets a delete through.
func (rt *Router) cascadeAppBlock(r *http.Request, svc store.DesiredService) string {
	ctx := r.Context()
	if denied, err := rt.firstDeniedRef(r, AbilityWrite, []resourceRef{appRef(svc.Name)}); err != nil {
		return "could not check access to the app: " + err.Error()
	} else if denied != nil {
		return "you may not delete this app"
	}
	if st, ok := rt.apps.(appProtectionStore); ok {
		p, err := st.GetAppProtection(ctx, svc.Name)
		if err != nil {
			return "could not check app protection: " + err.Error()
		}
		if p != nil && p.Held {
			return p.Reason
		}
		if p != nil {
			return "app is protected: " + p.Reason + "; unprotect it first"
		}
	}
	if svc.EnvironmentID == "" || rt.environments == nil || ctx.Value(riskyApprovedKey{}) != nil {
		return ""
	}
	env, err := rt.environments.GetEnvironment(ctx, svc.EnvironmentID)
	if errors.Is(err, store.ErrEnvironmentNotFound) {
		return ""
	}
	if err != nil {
		return "could not check environment protection: " + err.Error()
	}
	if env.Protected {
		return "app is in a protected environment: " + hintDeleteProtected
	}
	if _, held, _ := rt.riskyAppGate(ctx, svc.EnvironmentID); held {
		return "deleting this app needs approval: delete it directly with DELETE /api/v1/apps/{name} so it is held for approval"
	}
	return ""
}

// refuseGatedScopeDelete stops a container delete that would drop a protected
// environment without write:sensitive, or a project under the approval hold.
// A failed lookup refuses. true means a response was written.
func (rt *Router) refuseGatedScopeDelete(w http.ResponseWriter, r *http.Request, sc cascadeScope) bool {
	for _, pid := range sc.projects {
		if rt.riskyProject(r.Context(), pid) {
			writeError(w, http.StatusConflict, "this project holds deletes for approval: delete its apps and environments one by one so each is held")
			return true
		}
	}
	for _, id := range sc.environments {
		env, err := rt.environments.GetEnvironment(r.Context(), id)
		if errors.Is(err, store.ErrEnvironmentNotFound) {
			continue
		}
		if err != nil {
			rt.internalError(w, "api: delete: check environment protection failed", err, slog.String("id", id))
			return true
		}
		if env.Protected && !rt.callerHasAbility(r, AbilityWriteSensitive) {
			writeError(w, http.StatusForbidden, "removing a protected environment needs "+AbilityWriteSensitive)
			return true
		}
		if env.Protected && rt.teamRoleDeniesProtected(r, id) {
			writeError(w, http.StatusForbidden, msgProtectedEnv)
			return true
		}
	}
	return false
}

func (rt *Router) databaseUsersOutside(ctx context.Context, dbName string, inScope map[string]bool) []string {
	users, err := rt.appsUsingDatabase(ctx, dbName)
	if err != nil {
		return []string{"(could not check: " + err.Error() + ")"}
	}
	var outside []string
	for _, u := range users {
		if !inScope[u] {
			outside = append(outside, u)
		}
	}
	sort.Strings(outside)
	return outside
}

// deleteWithMembers detaches members by default; with cascade they are removed first, so a retry resumes a partial failure.
func (rt *Router) deleteWithMembers(w http.ResponseWriter, r *http.Request, kind string, scope func(context.Context) (cascadeScope, error), remove func(context.Context, cascadeScope) error) {
	ctx := r.Context()
	cascade := r.URL.Query().Get("cascade") == "true"
	cleanupKinds, err := parseRemovalKinds(r.URL.Query())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(cleanupKinds) > 0 && !cascade {
		writeError(w, http.StatusBadRequest, "cleanup needs cascade=true: without it the apps keep running")
		return
	}
	// The scope is resolved even without cascade: removing the container drops its environments, so their gates apply either way.
	full, err := scope(ctx)
	if err != nil {
		rt.internalError(w, "api: delete "+kind+": resolve members failed", err)
		return
	}
	if rt.refuseGatedScopeDelete(w, r, full) {
		return
	}
	var sc cascadeScope
	if cascade {
		sc = full.deduped()
	}
	// A released hold is checked once before anything goes: a cascade changes the state it covered.
	if cascade {
		if err := store.SpendWriteGuard(ctx); err != nil {
			rt.internalError(w, "api: delete "+kind+" not run", err)
			return
		}
	}
	resp := rt.tearDownScope(r, sc, cleanupKinds)
	if resp.Status == cascadeStatusPartial {
		rt.logger.Warn("api: cascading delete incomplete", slog.String("kind", kind), slog.Int("failed", len(resp.Failed)))
		writeJSON(w, http.StatusMultiStatus, resp)
		return
	}
	if err := remove(ctx, sc); err != nil {
		if errors.Is(err, store.ErrEnvironmentNotFound) || errors.Is(err, store.ErrProjectNotFound) || errors.Is(err, store.ErrOrganizationNotFound) {
			writeError(w, http.StatusNotFound, kind+" not found")
			return
		}
		rt.internalError(w, "api: delete "+kind+" failed", err)
		return
	}
	if cascade && (len(resp.DeletedApps) > 0 || len(resp.DeletedDatabases) > 0) {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// databaseStillExists tells a delete that lost a race from one that failed.
func (rt *Router) databaseStillExists(ctx context.Context, name string) bool {
	_, err := rt.databases.GetDesiredDatabase(ctx, name)
	return err == nil
}
