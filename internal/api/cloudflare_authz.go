package api

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

var cloudflareZoneIDRE = regexp.MustCompile(`^[a-f0-9]{32}$`)

const cloudflareIAMPrefix = "cloudflare:account"

// cloudflareIAMResource names a scope for IAM policies: cloudflare:account[/zone:<id>][/area:<x>].
func cloudflareIAMResource(s store.CloudflareScope) string {
	// ref: 1de0ee044572
	out := cloudflareIAMPrefix
	if s.Zone != "" {
		out += "/zone:" + s.Zone
	}
	if s.Area != "" {
		out += "/area:" + s.Area
	}
	return out
}

// cloudflareIAMAncestors lists the resource ids above a scope, nearest first.
func cloudflareIAMAncestors(s store.CloudflareScope) []string {
	var out []string
	if s.Zone != "" && s.Area != "" {
		out = append(out, cloudflareIAMResource(store.CloudflareScope{Zone: s.Zone}))
	}
	if s.Zone != "" || s.Area != "" {
		out = append(out, cloudflareIAMPrefix)
	}
	return out
}

// cloudflareActionAbility maps an action to the route ability the shared gate uses for audit and rate limits.
func cloudflareActionAbility(action string) string {
	for _, a := range store.CloudflareGrantActions() {
		if a.Name != action {
			continue
		}
		switch a.Tier {
		case "read":
			return AbilityRead
		case "write":
			return AbilityWrite
		}
	}
	return AbilityWriteSensitive
}

type cloudflareAuthzInput struct {
	Action string
	Scope  store.CloudflareScope
	Now    time.Time
	// Root is the caller's flat AbilityRoot.
	Root bool
	// Denied is true when an explicit IAM Deny on cloudflare:* matched the scope or an ancestor.
	Denied bool
	// Grants are the rows of the caller's teams in this org.
	Grants []store.CloudflareGrant
}

type cloudflareDecision struct {
	Allowed bool
	// Denied marks an explicit IAM Deny.
	Denied bool
	// Hidden asks for 404: the caller has no standing on this scope at all.
	Hidden bool
}

// authorizeCloudflare decides in order: explicit deny, root, then the union of unexpired grants on the
// scope or an ancestor. Actions that cannot be granted need root.
func authorizeCloudflare(in cloudflareAuthzInput) cloudflareDecision {
	if in.Denied {
		return cloudflareDecision{Denied: true}
	}
	if in.Root {
		return cloudflareDecision{Allowed: true}
	}
	held := cloudflareEffectiveActions(in.Grants, in.Scope, in.Now)
	if store.IsCloudflareGrantable(in.Action) && slices.Contains(held, in.Action) {
		return cloudflareDecision{Allowed: true}
	}
	return cloudflareDecision{Hidden: len(held) == 0}
}

// cloudflareEffectiveActions unions the actions of every unexpired grant that covers the scope.
func cloudflareEffectiveActions(grants []store.CloudflareGrant, res store.CloudflareScope, now time.Time) []string {
	var out []string
	for _, g := range grants {
		if g.ExpiresAt != nil && !now.Before(*g.ExpiresAt) {
			continue
		}
		sc, err := store.ParseCloudflareScope(g.Scope)
		if err != nil || !sc.Covers(res) {
			continue
		}
		for _, a := range g.Actions {
			if !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
	}
	return out
}

var (
	errCloudflareNoEscalation = errors.New("a grant cannot hold actions the grantor lacks")
	errCloudflareNeedsShare   = errors.New("sharing requires the cloudflare.share action on this scope")
	errCloudflareOutlives     = errors.New("a grant cannot outlive the grantor's own access")
)

type cloudflareGrantRequest struct {
	Now           time.Time
	Root          bool
	Scope         store.CloudflareScope
	Actions       []string
	GrantorGrants []store.CloudflareGrant
	ExpiresAt     *time.Time
}

// authorizeCloudflareGrant enforces no escalation: a non-root grantor needs share on the scope or above,
// may pass on only actions they hold there, and cannot outlive their own grant.
func authorizeCloudflareGrant(in cloudflareGrantRequest) error {
	if len(in.Actions) == 0 {
		return errors.New("a grant needs at least one action")
	}
	for _, a := range in.Actions {
		if !store.IsCloudflareGrantable(a) {
			return errors.New("action " + a + " cannot be granted")
		}
	}
	if in.Root {
		return nil
	}
	held := cloudflareEffectiveActions(in.GrantorGrants, in.Scope, in.Now)
	if !slices.Contains(held, store.CloudflareActionShare) {
		return errCloudflareNeedsShare
	}
	for _, a := range in.Actions {
		if !slices.Contains(held, a) {
			return errCloudflareNoEscalation
		}
	}
	return cloudflareCheckOutlive(in)
}

// cloudflareCheckOutlive bounds the new grant per action by the grants that hold both share and that action.
func cloudflareCheckOutlive(in cloudflareGrantRequest) error {
	var bound time.Time
	bounded := false
	for _, a := range in.Actions {
		latest, unbounded, found := cloudflareLatestExpiryFor(in.GrantorGrants, in.Scope, in.Now, a)
		if !found {
			return errCloudflareNoEscalation
		}
		if unbounded {
			continue
		}
		if !bounded || latest.Before(bound) {
			bound, bounded = latest, true
		}
	}
	if bounded && (in.ExpiresAt == nil || in.ExpiresAt.After(bound)) {
		return errCloudflareOutlives
	}
	return nil
}

// cloudflareLatestExpiryFor looks at live grants covering the scope that hold both share and the action.
// unbounded is true when one never expires; found is false when no grant holds both.
func cloudflareLatestExpiryFor(grants []store.CloudflareGrant, res store.CloudflareScope, now time.Time, action string) (latest time.Time, unbounded, found bool) {
	for _, g := range grants {
		if g.ExpiresAt != nil && !now.Before(*g.ExpiresAt) {
			continue
		}
		sc, err := store.ParseCloudflareScope(g.Scope)
		if err != nil || !sc.Covers(res) || !slices.Contains(g.Actions, store.CloudflareActionShare) || !slices.Contains(g.Actions, action) {
			continue
		}
		found = true
		if g.ExpiresAt == nil {
			return time.Time{}, true, true
		}
		if g.ExpiresAt.After(latest) {
			latest = *g.ExpiresAt
		}
	}
	return latest, false, found
}

// cloudflareGrantStore is the store surface grants and the evaluator need; *store.DB satisfies it.
type cloudflareGrantStore interface {
	UserTeamRoles(ctx context.Context, userID string) (map[string]string, error)
	GetOrganization(ctx context.Context, id string) (store.Organization, error)
	CreateCloudflareGrant(ctx context.Context, g store.CloudflareGrant) error
	GetCloudflareGrant(ctx context.Context, orgID, id string) (store.CloudflareGrant, error)
	ListCloudflareGrants(ctx context.Context, orgID, teamID, scope string) ([]store.CloudflareGrant, error)
	ListCloudflareGrantsForTeams(ctx context.Context, orgID string, teamIDs []string) ([]store.CloudflareGrant, error)
	UpdateCloudflareGrant(ctx context.Context, g store.CloudflareGrant) error
	DeleteCloudflareGrant(ctx context.Context, orgID, id string) error
}

func (rt *Router) cloudflareGrantStore() (cloudflareGrantStore, bool) {
	if s, ok := rt.apps.(cloudflareGrantStore); ok {
		return s, true
	}
	s, ok := rt.policies.(cloudflareGrantStore)
	return s, ok
}

// cloudflareGrantsFor loads the grants held by the caller's teams. A token acts as its owner,
// narrowed to the token's own team scope.
func (rt *Router) cloudflareGrantsFor(ctx context.Context, db cloudflareGrantStore, principalType, principalID string) ([]store.CloudflareGrant, error) {
	caller, err := rt.cloudCallerFor(ctx, db, principalType, principalID)
	if err != nil {
		return nil, err
	}
	teams := make([]string, 0, len(caller.teamRoles))
	for t := range caller.teamRoles {
		teams = append(teams, t)
	}
	return db.ListCloudflareGrantsForTeams(ctx, store.DefaultTeamID, teams)
}

func (rt *Router) cloudflareDenied(ctx context.Context, principalType, principalID, ability string, res store.CloudflareScope) (bool, error) {
	policies, err := rt.cloudflarePoliciesFor(ctx, principalType, principalID)
	if err != nil {
		return false, err
	}
	matched, allowed := evaluatePolicies(policies, ability, cloudflareIAMResource(res), cloudflareIAMAncestors(res)...)
	return matched && !allowed, nil
}

// cloudflarePoliciesFor adds the owner's policies to a token's, since a token acts as its owner and a
// Deny on either must hold. Session links are tokens, so they take the same path.
func (rt *Router) cloudflarePoliciesFor(ctx context.Context, principalType, principalID string) ([]store.Policy, error) {
	policies, err := rt.policies.ListPoliciesForPrincipal(ctx, principalType, principalID)
	if err != nil || principalType != store.PrincipalTypeToken {
		return policies, err
	}
	rec, err := rt.tokens.GetAPITokenByID(ctx, principalID)
	if err != nil {
		return nil, err
	}
	if rec.OwnerUserID == "" {
		return policies, nil
	}
	owner, err := rt.policies.ListPoliciesForPrincipal(ctx, store.PrincipalTypeUser, rec.OwnerUserID)
	if err != nil {
		return nil, err
	}
	return append(slices.Clone(policies), owner...), nil
}

// cloudflareZoneDenied returns a per-zone Deny check for filtering account-wide lists; on failure it has
// already written the error.
func (rt *Router) cloudflareZoneDenied(w http.ResponseWriter, r *http.Request, ability, area string) (func(zone string) bool, bool) {
	ptype, pid, _, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: cloudflare zone filter: resolve caller", err)
		return nil, false
	}
	policies, err := rt.cloudflarePoliciesFor(r.Context(), ptype, pid)
	if err != nil {
		rt.internalError(w, "api: cloudflare zone filter: policy lookup", err)
		return nil, false
	}
	return func(zone string) bool {
		if zone == "" {
			return false
		}
		res := store.CloudflareScope{Zone: zone, Area: area}
		matched, allowed := evaluatePolicies(policies, ability, cloudflareIAMResource(res), cloudflareIAMAncestors(res)...)
		return matched && !allowed
	}, true
}

// anyLiveCloudflareGrant reports whether the caller holds at least one unexpired grant anywhere.
func anyLiveCloudflareGrant(grants []store.CloudflareGrant, now time.Time) bool {
	return slices.ContainsFunc(grants, func(g store.CloudflareGrant) bool { return g.ExpiresAt == nil || now.Before(*g.ExpiresAt) })
}

// requireCloudflareAccess gates a hub route on one action over the scope scopeFn names. Root passes as
// before. A caller with no grants at all gets the plain ability refusal. A grant holder with no standing
// on the scope gets 404, and one with standing but not the action gets 403 missing_grant.
func (rt *Router) requireCloudflareAccess(action string, scopeFn func(*http.Request) store.CloudflareScope, next http.HandlerFunc) http.HandlerFunc {
	ability := cloudflareActionAbility(action)
	return func(w http.ResponseWriter, r *http.Request) {
		res := scopeFn(r)
		var verdict cloudflareDecision
		badZone := false
		decide := func(ctx context.Context, principalType, principalID string, abilities []string) (bool, error) {
			in := cloudflareAuthzInput{Action: action, Scope: res, Now: time.Now().UTC(), Root: hasAbility(abilities, AbilityRoot)}
			denied, err := rt.cloudflareDenied(ctx, principalType, principalID, ability, res)
			if err != nil {
				return false, err
			}
			in.Denied = denied
			// A token without the ability is refused before zone validation so it learns nothing from a 400.
			if !in.Root && !denied && principalType == store.PrincipalTypeToken && !hasAbility(abilities, ability) {
				return false, nil
			}
			// A session without the ability and without any live grant has no route to this action either, so it
			// learns nothing from a 400. A grant holder may exceed its abilities and falls through.
			if !in.Root && !denied && principalType != store.PrincipalTypeToken && !hasAbility(abilities, ability) {
				db, ok := rt.cloudflareGrantStore()
				if !ok {
					return false, nil
				}
				grants, gerr := rt.cloudflareGrantsFor(ctx, db, principalType, principalID)
				if gerr != nil {
					return false, gerr
				}
				if !anyLiveCloudflareGrant(grants, time.Now().UTC()) {
					return false, nil
				}
			}
			// A zone name would dodge a zone-scoped deny, so only a root caller with no policies may use one.
			if res.Zone != "" && !cloudflareZoneIDRE.MatchString(res.Zone) && !denied {
				if !in.Root || rt.hasAttachedPolicies(ctx, principalType, principalID) {
					badZone = true
					return true, nil
				}
			}
			if !in.Root && !denied {
				// A token never exceeds its own abilities, whatever its owner's teams were granted.
				if principalType == store.PrincipalTypeToken && !hasAbility(abilities, ability) {
					return false, nil
				}
				db, ok := rt.cloudflareGrantStore()
				if !ok {
					return false, nil
				}
				if in.Grants, err = rt.cloudflareGrantsFor(ctx, db, principalType, principalID); err != nil {
					return false, err
				}
				if !anyLiveCloudflareGrant(in.Grants, in.Now) {
					return false, nil
				}
			}
			verdict = authorizeCloudflare(in)
			return !verdict.Denied, nil
		}
		gate := func(w http.ResponseWriter, r *http.Request) {
			switch {
			case badZone:
				writeCloudflareError(w, http.StatusBadRequest, "invalid_zone_id", "the zone must be given as its 32 character id")
			case verdict.Hidden:
				writeCloudflareError(w, http.StatusNotFound, "not_found", "not found")
			case !verdict.Allowed:
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "missing_grant", "message": "your team lacks the grant for this action on this scope", "action": action})
			default:
				next(w, r)
			}
		}
		rt.requireAbilityDecided(ability, decide, gate)(w, r)
	}
}

func writeCloudflareError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"error": code, "message": msg})
}

// cloudflareZoneDNSScope is the scope of a zone's DNS routes; the zone is the path value.
func cloudflareZoneDNSScope(r *http.Request) store.CloudflareScope {
	return store.CloudflareScope{Zone: r.PathValue("zone"), Area: "dns"}
}

func cloudflareTunnelsScope(*http.Request) store.CloudflareScope {
	return store.CloudflareScope{Area: "tunnels"}
}

func cloudflareAccountScope(*http.Request) store.CloudflareScope { return store.CloudflareScope{} }

func (rt *Router) hasAttachedPolicies(ctx context.Context, principalType, principalID string) bool {
	policies, err := rt.cloudflarePoliciesFor(ctx, principalType, principalID)
	return err != nil || len(policies) > 0
}

// requireTunnelCNAMEZones checks the caller may write DNS in every zone a hostnames plan touches, so
// tunnels.write alone cannot create or repoint records in a zone the team has no dns.write on.
func (rt *Router) requireTunnelCNAMEZones(w http.ResponseWriter, r *http.Request, zones []string) bool {
	if len(zones) == 0 {
		return true
	}
	ptype, pid, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: cloudflare tunnel zones: resolve caller", err)
		return false
	}
	root := hasAbility(abilities, AbilityRoot)
	var grants []store.CloudflareGrant
	if !root {
		if ptype == store.PrincipalTypeToken && !hasAbility(abilities, cloudflareActionAbility(store.CloudflareActionDNSWrite)) {
			writeCloudflareMissingGrant(w, store.CloudflareActionDNSWrite)
			return false
		}
		if db, ok := rt.cloudflareGrantStore(); ok {
			if grants, err = rt.cloudflareGrantsFor(r.Context(), db, ptype, pid); err != nil {
				rt.internalError(w, "api: cloudflare tunnel zones: load grants", err)
				return false
			}
		}
	}
	denied := map[string]bool{}
	for _, z := range zones {
		d, err := rt.cloudflareDenied(r.Context(), ptype, pid, cloudflareActionAbility(store.CloudflareActionDNSWrite), store.CloudflareScope{Zone: z, Area: "dns"})
		if err != nil {
			rt.internalError(w, "api: cloudflare tunnel zones: policy lookup", err)
			return false
		}
		denied[z] = d
	}
	switch cloudflareZoneWriteVerdict(zones, root, grants, time.Now().UTC(), func(z string) bool { return denied[z] }) {
	case "denied":
		writeCloudflareError(w, http.StatusForbidden, "forbidden", "an access policy denies DNS writes in a zone this change touches")
		return false
	case "missing":
		writeCloudflareMissingGrant(w, store.CloudflareActionDNSWrite)
		return false
	}
	return true
}

// cloudflareZoneWriteVerdict answers "denied", "missing" or "" for dns.write on every zone, deny first.
func cloudflareZoneWriteVerdict(zones []string, root bool, grants []store.CloudflareGrant, now time.Time, isDenied func(zone string) bool) string {
	verdict := ""
	for _, z := range zones {
		d := authorizeCloudflare(cloudflareAuthzInput{Action: store.CloudflareActionDNSWrite, Scope: store.CloudflareScope{Zone: z, Area: "dns"}, Now: now, Root: root, Denied: isDenied(z), Grants: grants})
		switch {
		case d.Denied:
			return "denied"
		case !d.Allowed:
			verdict = "missing"
		}
	}
	return verdict
}

func writeCloudflareMissingGrant(w http.ResponseWriter, action string) {
	writeJSON(w, http.StatusForbidden, map[string]string{"error": "missing_grant", "message": "your team lacks the grant for this action on this scope", "action": action})
}
