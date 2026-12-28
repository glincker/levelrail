package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type refKind string

const (
	refKindApp         refKind = "app"
	refKindDatabase    refKind = "database"
	refKindEnvironment refKind = "environment"
	refKindNode        refKind = "node"
	refKindProject     refKind = "project"
	refKindModel       refKind = "model"
	refKindAssetBucket refKind = "asset_bucket"
	refKindStaticSite  refKind = "static_site"
	// refKindRegistryCredential is a registry credential id; credentials are instance owned.
	refKindRegistryCredential refKind = "registry_credential" //nolint:gosec // kind label, not a credential
)

// resourceRef is a resource a request names in its body or query rather
// than its path.
type resourceRef struct {
	kind refKind
	id   string
}

func appRef(name string) resourceRef        { return resourceRef{refKindApp, name} }
func databaseRef(name string) resourceRef   { return resourceRef{refKindDatabase, name} }
func environmentRef(id string) resourceRef  { return resourceRef{refKindEnvironment, id} }
func nodeRef(id string) resourceRef         { return resourceRef{refKindNode, id} }
func modelRef(name string) resourceRef      { return resourceRef{refKindModel, name} }
func projectRef(id string) resourceRef      { return resourceRef{refKindProject, id} }
func assetBucketRef(id string) resourceRef  { return resourceRef{refKindAssetBucket, id} }
func staticSiteRef(name string) resourceRef { return resourceRef{refKindStaticSite, name} }
func registryCredentialRef(id string) resourceRef {
	return resourceRef{refKindRegistryCredential, id}
}
func appRefs(names []string) []resourceRef      { return mapRefs(names, appRef) }
func databaseRefs(names []string) []resourceRef { return mapRefs(names, databaseRef) }

func mapRefs(ids []string, f func(string) resourceRef) []resourceRef {
	out := make([]resourceRef, 0, len(ids))
	for _, id := range ids {
		out = append(out, f(id))
	}
	return out
}

func (ref resourceRef) notFoundMessage() string {
	return string(ref.kind) + " not found"
}

// refDenial is the answer for a refused reference. Callers pick their own
// unknown-resource status and message so a refusal is not an existence oracle.
type refDenial struct {
	status int
	msg    string
}

func notFoundAs(status int, msg string) refDenial { return refDenial{status, msg} }

// authorizeRefs checks every referenced resource with the same engine as the
// path routes and writes deny on the first refusal. Empty ids are skipped.
func (rt *Router) authorizeRefs(w http.ResponseWriter, r *http.Request, ability string, deny refDenial, refs ...resourceRef) bool {
	denied, err := rt.firstDeniedRef(r, ability, refs)
	if err != nil {
		rt.internalError(w, "api: resource ref authz", err)
		return false
	}
	if denied == nil {
		return true
	}
	msg := deny.msg
	if msg == "" {
		msg = denied.notFoundMessage()
	}
	writeError(w, deny.status, msg)
	return false
}

func (rt *Router) firstDeniedRef(r *http.Request, ability string, refs []resourceRef) (*resourceRef, error) {
	refs = slices.DeleteFunc(slices.Clone(refs), func(ref resourceRef) bool { return ref.id == "" })
	if len(refs) == 0 {
		return nil, nil
	}
	if m := projectAccessFrom(r.Context()); m != nil && m.allowsAll(ability, refs) {
		return nil, nil
	}
	c, err := rt.newRefCaller(r)
	if err != nil {
		return nil, err
	}
	return rt.firstDeniedRefFor(r.Context(), c, ability, refs)
}

// firstDeniedRefFor checks non-empty refs for an already resolved caller.
func (rt *Router) firstDeniedRefFor(ctx context.Context, c *refCaller, ability string, refs []resourceRef) (*resourceRef, error) {
	for i := range refs {
		if refs[i].id == "" {
			continue
		}
		ok, err := rt.refAllowed(ctx, c, ability, refs[i])
		if err != nil {
			return nil, fmt.Errorf("%s %q: %w", refs[i].kind, refs[i].id, err)
		}
		if !ok {
			return &refs[i], nil
		}
	}
	return nil, nil
}

func (rt *Router) newRefCaller(r *http.Request) (*refCaller, error) {
	if m := projectAccessFrom(r.Context()); m != nil {
		// Same request, same caller: a copy keeps lazy loads off the shared memo.
		c := m.caller
		return &c, nil
	}
	// A typed nil memo is authMemoBypass: that caller wants a fresh answer.
	memo, set := r.Context().Value(authMemoKey{}).(*authMemo)
	if c, ok := r.Context().Value(readCallerKey{}).(refCaller); ok && (!set || memo != nil) {
		return &c, nil
	}
	principalType, principalID, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		return nil, fmt.Errorf("resolve caller: %w", err)
	}
	policies, err := rt.policies.ListPoliciesForPrincipal(r.Context(), principalType, principalID)
	if err != nil {
		return nil, fmt.Errorf("list policies: %w", err)
	}
	return &refCaller{principalType: principalType, principalID: principalID, abilities: abilities, policies: policies}, nil
}

type readCallerKey struct{}

// withReadCaller resolves the caller once for a read that asks about it many times. Never use it
// on a path that writes: a later policy change is not seen. On error each check resolves for itself.
func (rt *Router) withReadCaller(r *http.Request) *http.Request {
	c, err := rt.newRefCaller(r)
	if err != nil {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), readCallerKey{}, *c))
}

// authorizeReadableServices drops the services the caller may not read, the
// same answer a filtered list gives.
func (rt *Router) authorizeReadableServices(r *http.Request, svcs []store.DesiredService) ([]store.DesiredService, error) {
	if len(svcs) == 0 {
		return svcs, nil
	}
	c, err := rt.newRefCaller(r)
	if err != nil {
		return nil, err
	}
	out := make([]store.DesiredService, 0, len(svcs))
	for _, svc := range svcs {
		ok, err := rt.refAllowed(r.Context(), c, AbilityRead, appRef(svc.Name))
		if err != nil {
			return nil, fmt.Errorf("app %q: %w", svc.Name, err)
		}
		if ok {
			out = append(out, svc)
		}
	}
	return out, nil
}

type refCaller struct {
	principalType, principalID string
	abilities                  []string
	policies                   []store.Policy
	teamsLoaded                bool
	teams                      *teamScope
	visLoaded                  bool
	vis                        store.Visibility
	grantedProjects            map[string]bool
	// project is the record the access gate already read, when there is one.
	project store.Project
}

func (rt *Router) refAllowed(ctx context.Context, c *refCaller, ability string, ref resourceRef) (bool, error) {
	switch ref.kind {
	case refKindApp, refKindDatabase, refKindStaticSite:
		if ref.kind == refKindDatabase {
			if bad, err := rt.unfinishedMaskedCopy(ctx, ref.id); err != nil || bad {
				return false, err
			}
		}
		allowed, hidden, err := rt.authorizeResourceInEnvironment(ctx, c.principalType, c.principalID, c.abilities, c.policies, ability, string(ref.kind)+":"+ref.id)
		return allowed && !hidden, err
	case refKindNode:
		return authorizeResource(c.abilities, c.policies, ability, resourcePrefixNode+ref.id), nil
	case refKindModel:
		// Models are instance owned, matching the team gate on /models/{name}.
		if !c.teamsLoaded {
			teams, err := rt.principalTeamScope(ctx, c.principalType, c.principalID)
			if err != nil {
				return false, err
			}
			c.teams, c.teamsLoaded = teams, true
		}
		if c.teams != nil && !c.teams.instance {
			return false, nil
		}
		return authorizeResource(c.abilities, c.policies, ability, "model:"+ref.id), nil
	case refKindRegistryCredential:
		// Instance owned: a team scoped caller needs an explicit IAM allow, base abilities do not count.
		if !c.teamsLoaded {
			teams, err := rt.principalTeamScope(ctx, c.principalType, c.principalID)
			if err != nil {
				return false, err
			}
			c.teams, c.teamsLoaded = teams, true
		}
		if c.teams != nil && !c.teams.instance {
			matched, allowed := evaluatePolicies(c.policies, ability, "registry-credential:"+ref.id)
			return matched && allowed, nil
		}
		return authorizeResource(c.abilities, c.policies, ability, "registry-credential:"+ref.id), nil
	case refKindEnvironment:
		return rt.environmentRefAllowed(ctx, c, ability, ref.id)
	case refKindProject:
		return rt.projectRefAllowed(ctx, c, ability, ref.id)
	case refKindAssetBucket:
		return rt.assetBucketAllowed(ctx, c.abilities, c.policies, ability, ref.id), nil
	}
	return false, fmt.Errorf("unknown resource kind %q", ref.kind)
}

// environmentRefAllowed mirrors the team gate on /environments/{id}, plus
// environment visibility and IAM on environment and environment-kind.
func (rt *Router) environmentRefAllowed(ctx context.Context, c *refCaller, ability, id string) (bool, error) {
	if !c.teamsLoaded {
		teams, err := rt.principalTeamScope(ctx, c.principalType, c.principalID)
		if err != nil {
			return false, err
		}
		c.teams, c.teamsLoaded = teams, true
	}
	abilities := c.abilities
	if c.teams != nil {
		owner, err := rt.ownerOfObject(ctx, string(refKindEnvironment), id)
		if errors.Is(err, store.ErrEnvironmentNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		role := c.teams.roleFor(&owner)
		if role == "" {
			return false, nil
		}
		abilities = capAbilities(abilities, owner.TeamID, role)
	}
	if !c.visLoaded {
		vis, err := rt.principalVisibility(ctx, c.principalType, c.principalID)
		if err != nil {
			return false, err
		}
		c.vis, c.visLoaded = vis, true
	}
	if !c.vis.Allows(id) {
		return false, nil
	}
	envRef := &store.EnvironmentRef{ID: id}
	if rt.environments != nil {
		if env, err := rt.environments.GetEnvironment(ctx, id); err == nil {
			envRef.Kind = env.Kind
		}
	}
	extra := environmentResources(envRef)
	return authorizeResource(abilities, c.policies, ability, extra[0], extra[1:]...), nil
}

// projectRefAllowed applies the team gate and IAM to a project named in a body.
func (rt *Router) projectRefAllowed(ctx context.Context, c *refCaller, ability, id string) (bool, error) {
	if !c.teamsLoaded {
		teams, err := rt.principalTeamScope(ctx, c.principalType, c.principalID)
		if err != nil {
			return false, err
		}
		c.teams, c.teamsLoaded = teams, true
	}
	abilities := c.abilities
	if c.teams != nil {
		owner, err := rt.projectOwner(ctx, c, id)
		if errors.Is(err, store.ErrProjectNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		role := c.teams.roleFor(&owner)
		if role == "" {
			return false, nil
		}
		abilities = capAbilities(abilities, owner.TeamID, role)
	}
	if !c.visLoaded {
		vis, err := rt.principalVisibility(ctx, c.principalType, c.principalID)
		if err != nil {
			return false, err
		}
		c.vis, c.visLoaded = vis, true
	}
	// A restricted caller sees a project only through an environment granted to it.
	if c.vis.Restricted {
		if c.grantedProjects == nil {
			granted, err := rt.grantedProjects(ctx, c.vis)
			if err != nil {
				return false, err
			}
			c.grantedProjects = granted
		}
		if !c.grantedProjects[id] {
			return false, nil
		}
	}
	return authorizeResource(abilities, c.policies, ability, "project:"+id), nil
}

func (rt *Router) projectOwner(ctx context.Context, c *refCaller, id string) (store.ResourceOwner, error) {
	if id != "" && c.project.ID == id {
		return store.ResourceOwner{TeamID: cmp.Or(c.project.OrgID, store.DefaultTeamID), ProjectID: id}, nil
	}
	return rt.ownerOfObject(ctx, string(refKindProject), id)
}

// authorizePlacementTarget is validatePlacementTarget for a request: a node
// an IAM Deny hides from the caller reads as unknown.
func (rt *Router) authorizePlacementTarget(r *http.Request, nodeID string) error {
	denied, err := rt.firstDeniedRef(r, AbilityWrite, []resourceRef{nodeRef(nodeID)})
	if err != nil {
		return err
	}
	if denied != nil {
		return store.ErrNodeNotFound
	}
	return rt.validatePlacementTarget(r.Context(), nodeID)
}

// authorizeRefPredicate returns a per-reference check that loads the caller
// once, for filtering a server-computed plan.
func (rt *Router) authorizeRefPredicate(r *http.Request, ability string) (func(resourceRef) (bool, error), error) {
	c, err := rt.newRefCaller(r)
	if err != nil {
		return nil, err
	}
	return func(ref resourceRef) (bool, error) {
		if ref.id == "" {
			return true, nil
		}
		return rt.refAllowed(r.Context(), c, ability, ref)
	}, nil
}

type systemDeployKey struct{}

// withSystemDeploy marks a context as an in-process system deploy with no caller to check.
func withSystemDeploy(ctx context.Context) context.Context {
	return context.WithValue(ctx, systemDeployKey{}, true)
}

func systemDeployFrom(ctx context.Context) bool {
	v, _ := ctx.Value(systemDeployKey{}).(bool)
	return v
}

// refuseDeniedNewName answers 403 when an explicit IAM deny matches a name about
// to be created. Only denies count: team roles and base abilities are already
// enforced by the route, and a name with no owner yet would fail them wrongly.
func (rt *Router) refuseDeniedNewName(w http.ResponseWriter, r *http.Request, name string) bool {
	if systemDeployFrom(r.Context()) {
		// Only in-process system paths set this marker; they are authorized upstream.
		return true
	}
	c, err := rt.newRefCaller(r)
	if err != nil {
		writeError(w, http.StatusForbidden, "could not resolve the caller for "+name)
		return false
	}
	for _, a := range []string{AbilityWrite, AbilityDeploy} {
		if matched, allowed := evaluatePolicies(c.policies, a, "app:"+name); matched && !allowed {
			writeError(w, http.StatusForbidden, "an access rule denies creating an app named "+name)
			return false
		}
	}
	return true
}

// authorizeServiceNames refuses a multi-service deploy under appName that
// would overwrite an existing service outside that app the caller may not
// write. It answers like a create name conflict, which is no new oracle.
func (rt *Router) authorizeServiceNames(w http.ResponseWriter, r *http.Request, appName string, names []string) bool {
	previous, err := rt.appGroups.ListServicesByApp(r.Context(), appName)
	if err != nil {
		rt.internalError(w, "api: service names: list members", err)
		return false
	}
	// Joining a group with no service left would take over the static sites it holds.
	groupRefs, err := rt.siteGroupRefs(r.Context(), appName)
	if err != nil {
		rt.internalError(w, "api: service names: check static sites of the app", err)
		return false
	}
	if !rt.authorizeRefs(w, r, AbilityDeploy, notFoundAs(http.StatusConflict, "an app named "+appName+" already exists"), groupRefs...) {
		return false
	}
	member := map[string]bool{appName: true}
	for _, p := range previous {
		member[p.Name] = true
	}
	for _, n := range names {
		if member[n] && n != appName {
			continue
		}
		if _, err := rt.apps.GetDesiredService(r.Context(), n); errors.Is(err, store.ErrServiceNotFound) {
			if !rt.authorizeStaticSiteName(w, r, n) {
				return false
			}
			if n == appName {
				continue
			}
			taken, terr := rt.stackNameTaken(r.Context(), n)
			if terr != nil {
				rt.internalError(w, "api: service names: check stack name", terr)
				return false
			}
			if taken {
				rt.writeNameTaken(r.Context(), w, n, "an app named "+n+" already exists")
				return false
			}
			if !rt.refuseDeniedNewName(w, r, n) {
				return false
			}
			continue
		} else if err != nil {
			rt.internalError(w, "api: service names: check existing service", err)
			return false
		}
		if n == appName {
			continue
		}
		if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusConflict, "an app named "+n+" already exists"), appRef(n)) {
			return false
		}
	}
	if !rt.authorizeAgentServiceNames(w, r, appName, names) || !rt.refuseAgentTargets(w, r, appName, member, names) {
		return false
	}
	// An existing group is a redeploy: a write deny must not block it when deploy is allowed.
	if len(previous) > 0 {
		return true
	}
	if _, err := rt.apps.GetDesiredService(r.Context(), appName); err == nil {
		return true
	}
	if taken, err := rt.branchDeployNameTaken(r.Context(), appName); err != nil {
		rt.internalError(w, "api: service names: check branch deploy name", err)
		return false
	} else if taken {
		rt.writeNameTaken(r.Context(), w, appName, "an app named "+appName+" already exists")
		return false
	}
	return rt.refuseDeniedNewName(w, r, appName)
}

// authorizeAgentServiceNames applies the agent deploy limits of each existing
// service named, group members included, unless the route path already covered it.
func (rt *Router) authorizeAgentServiceNames(w http.ResponseWriter, r *http.Request, appName string, names []string) bool {
	others := make([]string, 0, len(names))
	for _, n := range names {
		if n == appName && r.PathValue("name") == appName {
			continue
		}
		if _, err := rt.apps.GetDesiredService(r.Context(), n); errors.Is(err, store.ErrServiceNotFound) {
			continue
		} else if err != nil {
			rt.internalError(w, "api: service names: check existing service", err)
			return false
		}
		others = append(others, n)
	}
	return rt.authorizeAgentTargets(w, r, refKindApp, AbilityDeploy, others...)
}

// authorizeAgentTargets refuses an agent that may not reach an app or database
// the request names outside its path. It writes the response itself.
func (rt *Router) authorizeAgentTargets(w http.ResponseWriter, r *http.Request, kind refKind, ability string, names ...string) bool {
	for _, n := range names {
		reason, err := rt.agentTargetRefusal(r, kind, ability, n)
		if err != nil {
			rt.internalError(w, "api: check agent access", err)
			return false
		}
		if reason != "" {
			writeError(w, http.StatusForbidden, reason)
			return false
		}
	}
	return true
}

// agentTargetRefusal applies the agent limits a direct call on the named app or
// database would meet. A GET is judged as a read of it, anything else as a change.
func (rt *Router) agentTargetRefusal(r *http.Request, kind refKind, ability, name string) (string, error) {
	rec, err := rt.callerAgentToken(r)
	if err != nil || rec == nil || name == "" {
		return "", err
	}
	if kind == refKindDatabase {
		if _, external, err := rt.lookupAppDatabase(r.Context(), name); external {
			return rt.agentExternalDatabaseRefusal(r, rec, ability, name)
		} else if err != nil && !errors.Is(err, store.ErrDatabaseNotFound) {
			return "", err
		}
	}
	base := "/api/v1/" + string(kind) + "s/{name}"
	method, suffix := http.MethodPost, "/deploys"
	if kind == refKindDatabase {
		suffix = "/links"
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		method, suffix, ability = http.MethodGet, "", AbilityRead
	}
	return rt.agentAccessRefusal(r.Context(), rec, agentRequest{
		Ability: ability, Method: method, Pattern: method + " " + base + suffix,
		Path:         "/api/v1/" + string(kind) + "s/" + name + suffix,
		ResourceKind: string(kind), ResourceName: name,
	})
}

// agentExternalDatabaseRefusal applies the mode and project limits to an external
// database, which has no environment to check. An agent without production reach gets no new one.
func (rt *Router) agentExternalDatabaseRefusal(r *http.Request, rec *store.APIToken, ability, name string) (string, error) {
	ext, err := rt.externalDatabases.GetExternalDatabase(r.Context(), name)
	if err != nil {
		return "", err
	}
	method := http.MethodPost
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		method, ability = http.MethodGet, AbilityRead
	}
	return rt.agentAccessRefusal(r.Context(), rec, agentRequest{
		Ability: ability, Method: method, Pattern: method + " /api/v1/projects/{id}/resources",
		Path: "/api/v1/projects/" + ext.ProjectID + "/resources", ProjectPathID: ext.ProjectID,
	})
}

// newExternalDatabaseRefs drops the external databases appName already uses,
// which no agent limit refuses again.
func (rt *Router) newExternalDatabaseRefs(ctx context.Context, appName string, names []string) ([]string, error) {
	if appName == "" || len(names) == 0 {
		return names, nil
	}
	services, err := rt.appGroups.ListServicesByApp(ctx, appName)
	if err != nil {
		return nil, err
	}
	own, err := rt.apps.GetDesiredService(ctx, appName)
	if err == nil {
		services = append(services, *own)
	} else if !errors.Is(err, store.ErrServiceNotFound) {
		return nil, err
	}
	held := map[string]bool{}
	for _, svc := range services {
		for _, ref := range svc.DatabaseEnv {
			held[ref.Database] = true
		}
		if svc.DatabaseAttachment != nil {
			held[svc.DatabaseAttachment.DatabaseName] = true
		}
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		if held[n] {
			_, external, err := rt.lookupAppDatabase(ctx, n)
			if err != nil && !errors.Is(err, store.ErrDatabaseNotFound) {
				return nil, err
			}
			if external {
				continue
			}
		}
		out = append(out, n)
	}
	return out, nil
}

// authorizeAgentDestination keeps an agent limited to certain projects from
// moving a resource into any other one.
func (rt *Router) authorizeAgentDestination(w http.ResponseWriter, r *http.Request, projectID string) bool {
	rec, err := rt.callerAgentToken(r)
	if err != nil {
		rt.internalError(w, "api: check agent access", err)
		return false
	}
	if rec == nil {
		return true
	}
	reason, err := rt.agentScopeRefusal(r.Context(), agentRequest{
		Ability: AbilityWrite, Method: http.MethodPost, Pattern: "POST /api/v1/projects/{id}/resources", ProjectPathID: projectID,
	})
	if err != nil {
		rt.internalError(w, "api: check agent access", err)
		return false
	}
	if reason != "" {
		writeError(w, http.StatusForbidden, reason)
		return false
	}
	return true
}

// specServiceNames mirrors deploy.DeploySpec's service naming.
func specServiceNames(appName, single string, services map[string]spec.Service) []string {
	if single != "" {
		return []string{single}
	}
	out := make([]string, 0, len(services))
	for key := range services {
		out = append(out, appName+"-"+key)
	}
	return out
}

// requireEnvironmentGrant refuses a path-named environment the caller's
// grants, team scope or IAM hide, answering like an unknown id so the 404
// never reveals the environment exists.
func (rt *Router) requireEnvironmentGrant(ability string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !rt.authorizeRefs(w, r, ability, notFoundAs(http.StatusNotFound, "environment not found"), environmentRef(r.PathValue("id"))) {
			return
		}
		next(w, r)
	}
}

// filterEnvironmentGrants drops environments a granted-visibility caller was
// not given, before any paging. Unrestricted callers skip the per-row check.
func (rt *Router) filterEnvironmentGrants(r *http.Request, envs []store.EnvironmentWithCounts) ([]store.EnvironmentWithCounts, error) {
	return filterByEnvironmentGrant(rt, r, envs, func(e store.EnvironmentWithCounts) string { return e.ID })
}

// filterProjectEnvironmentGrants is the per-project list variant.
func (rt *Router) filterProjectEnvironmentGrants(r *http.Request, envs []store.Environment) ([]store.Environment, error) {
	return filterByEnvironmentGrant(rt, r, envs, func(e store.Environment) string { return e.ID })
}

func filterByEnvironmentGrant[T any](rt *Router, r *http.Request, envs []T, id func(T) string) ([]T, error) {
	c, err := rt.newRefCaller(r)
	if err != nil {
		return nil, err
	}
	vis, err := rt.principalVisibility(r.Context(), c.principalType, c.principalID)
	if err != nil {
		return nil, err
	}
	if !vis.Restricted {
		return envs, nil
	}
	out := envs[:0:0]
	for _, e := range envs {
		ok, err := rt.environmentRefAllowed(r.Context(), c, AbilityRead, id(e))
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, e)
		}
	}
	return out, nil
}
