package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

type teamScopeKey struct{}

// callerTeamScope returns the team scope the gate resolved for this request.
// ok is false outside a gated request, where callers must not assume access.
func callerTeamScope(ctx context.Context) (scope *teamScope, ok bool) {
	scope, ok = ctx.Value(teamScopeKey{}).(*teamScope)
	return scope, ok
}

// instanceWideCaller reports whether the caller may see details that span
// teams or describe the host. An unknown caller may not.
func instanceWideCaller(ctx context.Context) bool {
	scope, ok := callerTeamScope(ctx)
	return ok && (scope == nil || scope.instance)
}

// tenantRoutes are the instance wide routes a member of only non-default
// teams may call. Each one filters by team itself; everything else answers
// 403 for them, so a new route is closed to tenants until reviewed.
var tenantRoutes = map[string]bool{
	"GET /api/v1/apps": true,
	// Reads show only groups and runs whose every app the caller can read; writes stay instance wide.
	"GET /api/v1/release-groups":                  true,
	"GET /api/v1/release-groups/{name}/runs":      true,
	"GET /api/v1/release-groups/{name}/runs/{id}": true,
	"POST /api/v1/apps":                           true,
	// Refs are checked against the caller's scope and host facts are withheld from tenants.
	"POST /api/v1/preflight":                   true,
	"GET /api/v1/apps/resource-usage":          true,
	"POST /api/v1/sleep/bulk":                  true,
	"POST /api/v1/sleep/bulk/plan":             true,
	"GET /api/v1/sleep/schedules":              true,
	"POST /api/v1/sleep/schedules":             true,
	"DELETE /api/v1/sleep/schedules/{id}":      true,
	"PATCH /api/v1/sleep/schedules/{id}":       true,
	"POST /api/v1/sleep/schedules/{id}/pause":  true,
	"POST /api/v1/sleep/schedules/{id}/resume": true,
	"POST /api/v1/sleep/schedules/{id}/run":    true,
	// Every entry is filtered by the caller's own app, database and schedule access.
	"GET /api/v1/schedules":           true,
	"GET /api/v1/databases":           true,
	"POST /api/v1/databases":          true,
	"GET /api/v1/deployments":         true,
	"GET /api/v1/deployments/summary": true,
	"GET /api/v1/deployments/stream":  true,
	"GET /api/v1/events/changes":      true,
	"GET /api/v1/deploy-approvals":    true,
	// Each batch row gets the single approval team check and hidden rows are skipped.
	"POST /api/v1/deploy-approvals/batches/{batch}/approve": true,
	"GET /api/v1/attention/feed":                            true,
	// Each class applies its own source route's team, ability and visibility rules.
	"GET /api/v1/update-center": true,
	// Cloud accounts filter by grant or owning team and answer 404 outside it.
	"GET /api/v1/cloud-accounts":      true,
	"GET /api/v1/cloud-accounts/{id}": true,
	// Instance reads, power actions, tags and spend answer by grant too; resize and terminate stay instance wide.
	"GET /api/v1/me/cloud-access":                                                      true,
	"GET /api/v1/cloud-accounts/{id}/instances":                                        true,
	"GET /api/v1/cloud-accounts/{id}/instances/{iid}":                                  true,
	"GET /api/v1/cloud-accounts/{id}/machines":                                         true,
	"GET /api/v1/cloud-accounts/{id}/machines/{mid}":                                   true,
	"GET /api/v1/cloud-accounts/{id}/machines/{mid}/firewall":                          true,
	"POST /api/v1/cloud-accounts/{id}/machines/{mid}/firewall/sync":                    true,
	"POST /api/v1/cloud-accounts/{id}/instances/{iid}/actions":                         true,
	"PUT /api/v1/cloud-accounts/{id}/instances/{iid}/tags":                             true,
	"GET /api/v1/cloud-accounts/{id}/spend":                                            true,
	"POST /api/v1/cloud-accounts/{id}/spend/refresh":                                   true,
	"GET /api/v1/cloud-accounts/{id}/spend/estimate":                                   true,
	"GET /api/v1/cloud-accounts/{id}/aws/ecr/repositories":                             true,
	"GET /api/v1/cloud-accounts/{id}/aws/acm/certificates":                             true,
	"GET /api/v1/cloud-accounts/{id}/aws/audit":                                        true,
	"GET /api/v1/cloud-accounts/{id}/aws/cloudfront/distributions":                     true,
	"GET /api/v1/cloud-accounts/{id}/aws/cloudfront/distributions/{did}":               true,
	"GET /api/v1/cloud-accounts/{id}/aws/cloudfront/distributions/{did}/invalidations": true,
	"GET /api/v1/cloud-accounts/{id}/aws/ssm/instances":                                true,
	"GET /api/v1/cloud-accounts/{id}/aws/rds/instances":                                true,
	"GET /api/v1/cloud-accounts/{id}/aws/rds/instances/{rid}":                          true,
	"GET /api/v1/cloud-accounts/{id}/aws/guard":                                        true,
	// Each section is replayed through the gate as its own request.
	"GET /api/v1/shell":                  true,
	"GET /api/v1/shell/live":             true,
	"GET /api/v1/home/bundle":            true,
	"GET /api/v1/traffic/summary":        true,
	"GET /api/v1/usage/summary":          true,
	"GET /api/v1/storage/volume-usage":   true,
	"GET /api/v1/static-sites":           true,
	"GET /api/v1/domains":                true,
	"GET /api/v1/domains/dns-provider":   true,
	"GET /api/v1/domains/dns-status":     true,
	"GET /api/v1/domains/watch":          true,
	"GET /api/v1/domains/{domain}/watch": true,
	"GET /api/v1/projects":               true,
	"POST /api/v1/projects":              true,
	"GET /api/v1/environments":           true,
	"GET /api/v1/organizations":          true,
	"GET /api/v1/teams":                  true,
	"GET /api/v1/search":                 true,
	"GET /api/v1/search/suggest":         true,
	"GET /api/v1/teams/roles":            true,
	"POST /api/v1/team-invites/accept":   true,
	// The handler limits a team admin to subjects in teams they administer.
	"GET /api/v1/access/effective":     true,
	"GET /api/v1/team-invites/{token}": true,
	// Mail resources filter by the owning team and answer 404 outside it.
	"GET /api/v1/mail/domains":                       true,
	"POST /api/v1/mail/domains":                      true,
	"GET /api/v1/mail/mailboxes":                     true,
	"POST /api/v1/mail/mailboxes":                    true,
	"POST /api/v1/mail/mailboxes/{address}/suspend":  true,
	"POST /api/v1/mail/mailboxes/{address}/resume":   true,
	"POST /api/v1/mail/mailboxes/{address}/password": true,
	"DELETE /api/v1/mail/mailboxes/{address}":        true,
	"GET /api/v1/mail/aliases":                       true,
	"POST /api/v1/mail/aliases":                      true,
	"DELETE /api/v1/mail/aliases/{address}":          true,
	// The handler answers 404 for a deleted app whose team the caller is not in.
	"POST /api/v1/recently-deleted/{kind}/{name}/restore": true,
}

// teamOwnedPrefixes are path prefixes whose {id} names a team owned object;
// the gate resolves the owning team and checks the caller's role there.
var teamOwnedPrefixes = []struct {
	prefix string
	kind   string
}{
	{"/api/v1/projects/{id}", "project"},
	{"/api/v1/environments/{id}", "environment"},
	{"/api/v1/organizations/{id}", "team"},
	{"/api/v1/teams/{id}", "team"},
}

// withTeamGate wraps a gated handler with the team boundary for routes the
// resource gate does not already cover.
func (rt *Router) withTeamGate(required string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		principalType, principalID, abilities, err := rt.callerPrincipal(r)
		if err != nil {
			rt.internalError(w, "api: team gate: resolve caller", err)
			return
		}
		scope, err := rt.principalTeamScope(r.Context(), principalType, principalID)
		if err != nil {
			rt.internalError(w, "api: team gate: resolve scope", err)
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), teamScopeKey{}, scope))
		if scope == nil {
			next(w, r)
			return
		}
		status, msg, err := rt.teamRouteDecision(r, scope, required, abilities)
		if err != nil {
			rt.internalError(w, "api: team gate: decide", err)
			return
		}
		if status != 0 {
			rt.logger.Info("api: team gate denied", slog.String("pattern", r.Pattern), slog.String("principal_id", principalID), slog.Int("status", status))
			writeError(w, status, msg)
			return
		}
		next(w, r)
	}
}

const (
	msgInstanceOnly   = "this is an instance wide action; ask an instance admin, or switch to a team you can manage"
	msgProtectedEnv   = "protected environments can only be changed or deleted by a team admin or owner"
	msgTeamRoleTooLow = "your team role does not allow this; ask a team admin or owner"
)

// teamRouteDecision returns 0 to allow, or the status and message to deny.
func (rt *Router) teamRouteDecision(r *http.Request, scope *teamScope, required string, abilities []string) (int, string, error) {
	_, path, _ := strings.Cut(r.Pattern, " ")
	if strings.HasPrefix(path, "/api/v1/apps/{name}") || strings.HasPrefix(path, "/api/v1/databases/{name}") {
		return 0, "", nil
	}
	if strings.HasPrefix(path, "/api/v1/auth/") {
		return 0, "", nil
	}
	// By design any signed-in principal may read any user's photo by id; it is the same image shown beside their name.
	// Profile photos are account level: any signed-in member may read one, and writes act on the caller only.
	if path == "/api/v1/account/avatar" || path == "/api/v1/account/avatar/import" || path == "/api/v1/users/{id}/avatar" {
		return 0, "", nil
	}
	if strings.HasPrefix(path, "/api/v1/deploy-approvals/{id}") {
		return rt.approvalDecision(r, scope, required, abilities)
	}
	for _, p := range teamOwnedPrefixes {
		if path != p.prefix && !strings.HasPrefix(path, p.prefix+"/") {
			continue
		}
		if path == "/api/v1/teams/{id}/members/me" {
			return 0, "", nil
		}
		owner, err := rt.ownerOfObject(r.Context(), p.kind, r.PathValue("id"))
		if errors.Is(err, store.ErrProjectNotFound) || errors.Is(err, store.ErrEnvironmentNotFound) {
			return http.StatusNotFound, p.kind + " not found", nil
		}
		if err != nil {
			return 0, "", err
		}
		role := scope.roleFor(&owner)
		if p.kind == "team" {
			// A project scoped token must not reach org wide env or settings that flow into every project.
			if scope.projectID != "" && (r.Method != http.MethodGet || path != p.prefix) {
				return http.StatusNotFound, p.kind + " not found", nil
			}
			role = scope.roleOfTeam(owner.TeamID)
		}
		if role == "" {
			return http.StatusNotFound, p.kind + " not found", nil
		}
		if !hasAbility(capAbilities(abilities, owner.TeamID, role), required) {
			return http.StatusForbidden, msgTeamRoleTooLow, nil
		}
		// Undo is held for approval by its own handler, so a developer must reach that hold.
		if p.kind == "environment" && !strings.HasSuffix(path, "/promotions/{promotionId}/undo") && rt.protectedEnvDenied(r.Context(), role, required, r.PathValue("id")) {
			return http.StatusForbidden, msgProtectedEnv, nil
		}
		if p.kind == "team" && r.Method == http.MethodDelete && path == p.prefix && role != store.TeamRoleOwner {
			return http.StatusForbidden, "only a team owner can delete the team", nil
		}
		return 0, "", nil
	}
	if scope.instance || tenantRoutes[r.Pattern] {
		return 0, "", nil
	}
	if r.Pattern == "DELETE /api/v1/static-sites/{name}" {
		if owned, err := rt.teamOwnsStaticSite(r.Context(), scope, r.PathValue("name")); err != nil || owned {
			return 0, "", err
		}
	}
	return http.StatusForbidden, msgInstanceOnly, nil
}

// teamOwnsStaticSite reports whether the caller's teams hold every owner of a site's app group. The
// resource gate and the handler still check the ability and any deny.
func (rt *Router) teamOwnsStaticSite(ctx context.Context, scope *teamScope, name string) (bool, error) {
	owners, err := rt.staticSiteOwners(ctx, name)
	if err != nil {
		return false, err
	}
	for _, o := range owners {
		if scope.roleFor(o.owner) == "" {
			return false, nil
		}
	}
	return len(owners) > 0, nil
}

type approvalStore interface {
	GetDeployApproval(ctx context.Context, id string) (store.DeployApproval, error)
}

// approvalDecision authorizes a deploy approval by the resources it changes
// and reads. Approving is the protected environment gate, so it needs admin.
func (rt *Router) approvalDecision(r *http.Request, scope *teamScope, required string, abilities []string) (int, string, error) {
	db, ok := rt.teamDB().(approvalStore)
	if !ok {
		return http.StatusForbidden, msgInstanceOnly, nil
	}
	a, err := db.GetDeployApproval(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrDeployApprovalNotFound) {
		return http.StatusNotFound, "approval not found", nil
	}
	if err != nil {
		return 0, "", err
	}
	return rt.approvalScopeStatus(r.Context(), scope, a, required, abilities)
}

// approvalScopeStatus is approvalDecision's team check for a loaded approval,
// also re-run on each counted vote when a deploy needs several approvers.
func (rt *Router) approvalScopeStatus(ctx context.Context, scope *teamScope, a store.DeployApproval, required string, abilities []string) (int, string, error) {
	prefix := approvalResourcePrefix(a)
	for _, name := range []string{a.ServiceName, a.SourceServiceName} {
		if name == "" {
			continue
		}
		owners, err := rt.ownersForResource(ctx, prefix, name)
		if err != nil {
			return 0, "", err
		}
		// Visibility first for every owner, so a partial member of a compose stack gets the same 404.
		for _, o := range owners {
			// A database with no owner row must not fall back to the default team.
			if (prefix == resourcePrefixDatabase && o.owner == nil) || scope.roleFor(o.owner) == "" {
				return http.StatusNotFound, "approval not found", nil
			}
		}
		for _, o := range owners {
			role := scope.roleFor(o.owner)
			if !hasAbility(capAbilities(abilities, ownerTeam(o.owner), role), required) {
				return http.StatusForbidden, msgTeamRoleTooLow, nil
			}
			if required != AbilityRead && name == a.ServiceName && !store.TeamRoleAtLeast(role, store.TeamRoleAdmin) {
				return http.StatusForbidden, "deciding a protected environment deploy needs the admin or owner role", nil
			}
		}
	}
	return 0, "", nil
}

// approvalResourcePrefix is the kind of resource a.ServiceName names.
func approvalResourcePrefix(a store.DeployApproval) string {
	if a.Action == store.DeployApprovalActionMoveDatabase {
		return resourcePrefixDatabase
	}
	return resourcePrefixApp
}

// approvalVisibilityFilter reports whether the caller can read an approval,
// judging a database move by the database and everything else by the app.
func (rt *Router) approvalVisibilityFilter(r *http.Request) (func(store.DeployApproval) bool, error) {
	canSeeApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		return nil, err
	}
	abilities, policies, scope, err := rt.callerScope(r)
	if err != nil {
		return nil, fmt.Errorf("resolve caller scope: %w", err)
	}
	return func(a store.DeployApproval) bool {
		if approvalResourcePrefix(a) != resourcePrefixDatabase {
			return canSeeApp(a.ServiceName)
		}
		if len(policies) == 0 && !scope.restricted() {
			return true
		}
		if scope.teams != nil && scope.owner(resourcePrefixDatabase, a.ServiceName) == nil {
			return false
		}
		return scope.authorize(abilities, policies, AbilityRead, resourcePrefixDatabase, a.ServiceName)
	}, nil
}

// instanceMembersOnly closes a session only route to tenants. Used where a
// feature fans instance wide data out to whoever enrolls, like web push.
func (rt *Router) instanceMembersOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := rt.currentSessionUserID(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		scope, err := rt.principalTeamScope(r.Context(), store.PrincipalTypeUser, userID)
		if err != nil {
			rt.internalError(w, "api: instance members only", err)
			return
		}
		if scope != nil && !scope.instance {
			writeError(w, http.StatusForbidden, msgInstanceOnly)
			return
		}
		next(w, r)
	}
}

func (rt *Router) ownerOfObject(ctx context.Context, kind, id string) (store.ResourceOwner, error) {
	db := rt.teamDB()
	if db == nil {
		return store.ResourceOwner{TeamID: store.DefaultTeamID}, nil
	}
	switch kind {
	case "project":
		team, err := db.TeamOfProject(ctx, id)
		return store.ResourceOwner{TeamID: team, ProjectID: id}, err
	case "environment":
		return db.TeamOfEnvironment(ctx, id)
	}
	return store.ResourceOwner{TeamID: id}, nil
}

// protectedEnvDenied applies the protection rule to the environment object
// itself, so a developer cannot unprotect or delete it to escape the rule.
// Only the path gate calls it: body references must keep reaching approvals.
func (rt *Router) protectedEnvDenied(ctx context.Context, role, ability, id string) bool {
	if rt.environments == nil {
		return false
	}
	env, err := rt.environments.GetEnvironment(ctx, id)
	if errors.Is(err, store.ErrEnvironmentNotFound) {
		return false
	}
	if err != nil {
		return true // fail closed when protection cannot be read
	}
	return protectedDenied(role, ability, &store.EnvironmentRef{ID: id, Protected: env.Protected})
}

// teamRoleDeniesProtected reports whether the caller's team role is below admin
// for the team owning environment id; single user installs never deny.
func (rt *Router) teamRoleDeniesProtected(r *http.Request, id string) bool {
	scope, _ := callerTeamScope(r.Context())
	if scope == nil {
		return false
	}
	owner, err := rt.ownerOfObject(r.Context(), "environment", id)
	if err != nil {
		return !errors.Is(err, store.ErrEnvironmentNotFound)
	}
	return !store.TeamRoleAtLeast(scope.roleFor(&owner), store.TeamRoleAdmin)
}
