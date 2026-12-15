package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const cloudflareGrantIDPrefix = "cfg_"

type cloudflareGrantWire struct {
	ID        string     `json:"id"`
	TeamID    string     `json:"team_id"`
	TeamName  string     `json:"team_name"`
	Scope     string     `json:"scope"`
	Actions   []string   `json:"actions"`
	ExpiresAt *time.Time `json:"expires_at"`
	CreatedBy string     `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
}

type cloudflareGrantList struct {
	Grants         []cloudflareGrantWire        `json:"grants"`
	Actions        []store.CloudflareActionInfo `json:"actions"`
	NeverGrantable []string                     `json:"never_grantable"`
}

type cloudflareGrantBody struct {
	TeamID    string     `json:"team_id"`
	Scope     string     `json:"scope"`
	Actions   []string   `json:"actions"`
	ExpiresAt *time.Time `json:"expires_at"`
	DryRun    bool       `json:"dry_run"`
}

type cloudflareGrantPatch struct {
	Actions []string `json:"actions"`
	// ExpiresAt keeps the raw value so an omitted field (keep) differs from null (never expires).
	ExpiresAt json.RawMessage `json:"expires_at"`
}

// cloudflareGrantCaller is who is calling a grants route and what they hold.
type cloudflareGrantCaller struct {
	db     cloudflareGrantStore
	ptype  string
	pid    string
	root   bool
	grants []store.CloudflareGrant
}

// cloudflareGrantCallerFor resolves the caller. A token never exceeds its own abilities, so a
// token without the route ability is refused before any grant counts.
func (rt *Router) cloudflareGrantCallerFor(w http.ResponseWriter, r *http.Request, ability string) (cloudflareGrantCaller, bool) {
	// ref: 2f7ba15121ab
	ptype, pid, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: cloudflare grants: resolve caller", err)
		return cloudflareGrantCaller{}, false
	}
	c := cloudflareGrantCaller{ptype: ptype, pid: pid, root: hasAbility(abilities, AbilityRoot)}
	if !c.root && ptype == store.PrincipalTypeToken && !hasAbility(abilities, ability) {
		writeCloudflareError(w, http.StatusForbidden, "forbidden", "this token lacks the required ability (needs "+ability+")")
		return cloudflareGrantCaller{}, false
	}
	db, ok := rt.cloudflareGrantStore()
	if !ok {
		writeCloudflareError(w, http.StatusNotImplemented, "not_configured", "grants are not available on this control plane")
		return cloudflareGrantCaller{}, false
	}
	c.db = db
	if !c.root {
		if c.grants, err = rt.cloudflareGrantsFor(r.Context(), db, ptype, pid); err != nil {
			rt.internalError(w, "api: cloudflare grants: load caller grants", err)
			return cloudflareGrantCaller{}, false
		}
	}
	return c, true
}

func (rt *Router) cloudflareGrantWire(r *http.Request, db cloudflareGrantStore, g store.CloudflareGrant, names map[string]string) cloudflareGrantWire {
	name, ok := names[g.TeamID]
	if !ok {
		if o, err := db.GetOrganization(r.Context(), g.TeamID); err == nil {
			name = o.Name
		}
		names[g.TeamID] = name
	}
	return cloudflareGrantWire{ID: g.ID, TeamID: g.TeamID, TeamName: name, Scope: g.Scope, Actions: g.Actions, ExpiresAt: g.ExpiresAt, CreatedBy: g.CreatedBy, CreatedAt: g.CreatedAt}
}

// validateCloudflareGrantInput checks scope and actions strictly and writes the 400 itself.
func validateCloudflareGrantInput(w http.ResponseWriter, scope string, actions []string, needActions bool) (store.CloudflareScope, bool) {
	sc, err := store.ParseCloudflareScope(scope)
	if err != nil {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_scope", "scope must be account, zone:<id>, zone:<id>/area:<dns|edge> or account/area:<tunnels|workers|r2|access>")
		return sc, false
	}
	if needActions && len(actions) == 0 {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_action", "a grant needs at least one action")
		return sc, false
	}
	for _, a := range actions {
		switch {
		case slices.Contains(store.CloudflareNeverGrantable(), a):
			writeCloudflareError(w, http.StatusBadRequest, "action_not_grantable", "action "+a+" is root only")
			return sc, false
		case !store.IsCloudflareGrantable(a):
			writeCloudflareError(w, http.StatusBadRequest, "invalid_action", "unknown action "+a)
			return sc, false
		}
	}
	return sc, true
}

func validCloudflareExpiry(w http.ResponseWriter, t *time.Time) bool {
	if t != nil && !t.After(time.Now()) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_expires_at", "expires_at must be in the future")
		return false
	}
	return true
}

// authorizeCloudflareGrantWrite applies explicit deny, then no escalation. It writes the refusal.
func (rt *Router) authorizeCloudflareGrantWrite(w http.ResponseWriter, r *http.Request, c cloudflareGrantCaller, sc store.CloudflareScope, actions []string, expires *time.Time) bool {
	denied, err := rt.cloudflareDenied(r.Context(), c.ptype, c.pid, AbilityWriteSensitive, sc)
	if err != nil {
		rt.internalError(w, "api: cloudflare grants: policy lookup", err)
		return false
	}
	if denied {
		writeCloudflareError(w, http.StatusForbidden, "forbidden", "an access policy denies this action")
		return false
	}
	err = authorizeCloudflareGrant(cloudflareGrantRequest{Now: time.Now().UTC(), Root: c.root, Scope: sc, Actions: actions, GrantorGrants: c.grants, ExpiresAt: expires})
	if err != nil {
		writeCloudflareError(w, http.StatusForbidden, "no_escalation", err.Error())
		return false
	}
	return true
}

func (rt *Router) auditCloudflareGrant(r *http.Request, action string, g store.CloudflareGrant) {
	detail := map[string]any{"grant_id": g.ID, "team_id": g.TeamID, "scope": g.Scope, "actions": g.Actions}
	if g.ExpiresAt != nil {
		detail["expires_at"] = g.ExpiresAt.UTC().Format(time.RFC3339)
	}
	rt.auditCloud(r, action, detail)
}

func (rt *Router) handleListCloudflareGrants(w http.ResponseWriter, r *http.Request) {
	c, ok := rt.cloudflareGrantCallerFor(w, r, AbilityRead)
	if !ok {
		return
	}
	scope := r.URL.Query().Get("scope")
	if scope != "" {
		if _, err := store.ParseCloudflareScope(scope); err != nil {
			writeCloudflareError(w, http.StatusBadRequest, "invalid_scope", "scope must be a valid grant scope")
			return
		}
	}
	shared := cloudflareSharedScopes(c.grants, time.Now().UTC())
	if !c.root && len(shared) == 0 {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "missing_grant", "message": "listing grants needs root or the cloudflare.share grant", "action": store.CloudflareActionShare})
		return
	}
	rows, err := c.db.ListCloudflareGrants(r.Context(), store.DefaultTeamID, r.URL.Query().Get("team_id"), scope)
	if err != nil {
		rt.internalError(w, "api: list cloudflare grants", err)
		return
	}
	out := cloudflareGrantList{Grants: []cloudflareGrantWire{}, Actions: store.CloudflareGrantActions(), NeverGrantable: store.CloudflareNeverGrantable()}
	names := map[string]string{}
	for _, g := range rows {
		if !c.root && !cloudflareScopeShared(shared, g.Scope) {
			continue
		}
		out.Grants = append(out.Grants, rt.cloudflareGrantWire(r, c.db, g, names))
	}
	writeJSON(w, http.StatusOK, out)
}

// cloudflareSharedScopes lists the scopes where the caller holds an unexpired share action.
func cloudflareSharedScopes(grants []store.CloudflareGrant, now time.Time) []store.CloudflareScope {
	var out []store.CloudflareScope
	for _, g := range grants {
		if (g.ExpiresAt != nil && !now.Before(*g.ExpiresAt)) || !slices.Contains(g.Actions, store.CloudflareActionShare) {
			continue
		}
		if sc, err := store.ParseCloudflareScope(g.Scope); err == nil {
			out = append(out, sc)
		}
	}
	return out
}

func cloudflareScopeShared(shared []store.CloudflareScope, scope string) bool {
	res, err := store.ParseCloudflareScope(scope)
	return err == nil && slices.ContainsFunc(shared, func(s store.CloudflareScope) bool { return s.Covers(res) })
}

func (rt *Router) handleCreateCloudflareGrant(w http.ResponseWriter, r *http.Request) {
	c, ok := rt.cloudflareGrantCallerFor(w, r, AbilityWriteSensitive)
	if !ok {
		return
	}
	body, ok := decodeJSON[cloudflareGrantBody](w, r, 1<<16)
	if !ok {
		return
	}
	sc, ok := validateCloudflareGrantInput(w, body.Scope, body.Actions, true)
	if !ok || !validCloudflareExpiry(w, body.ExpiresAt) {
		return
	}
	if !rt.authorizeCloudflareGrantWrite(w, r, c, sc, body.Actions, body.ExpiresAt) {
		return
	}
	if _, err := c.db.GetOrganization(r.Context(), body.TeamID); errors.Is(err, store.ErrOrganizationNotFound) || body.TeamID == "" {
		writeCloudflareError(w, http.StatusNotFound, "team_not_found", "team not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: cloudflare grants: load team", err)
		return
	}
	id, err := newCloudID(cloudflareGrantIDPrefix)
	if err != nil {
		rt.internalError(w, "api: mint cloudflare grant id", err)
		return
	}
	g := store.CloudflareGrant{ID: id, OrgID: store.DefaultTeamID, TeamID: body.TeamID, Scope: sc.String(), Actions: slices.Compact(slices.Sorted(slices.Values(body.Actions))),
		ExpiresAt: body.ExpiresAt, CreatedBy: c.pid, CreatedAt: time.Now().UTC()}
	names := map[string]string{}
	if body.DryRun {
		existing, err := c.db.ListCloudflareGrants(r.Context(), store.DefaultTeamID, g.TeamID, g.Scope)
		if err != nil {
			rt.internalError(w, "api: cloudflare grants: dry run lookup", err)
			return
		}
		if len(existing) > 0 {
			writeCloudflareError(w, http.StatusConflict, "grant_exists", "this team already holds a grant on this scope; update it instead")
			return
		}
		g.ID = ""
		writeJSON(w, http.StatusOK, map[string]any{"plan": map[string]any{"create": rt.cloudflareGrantWire(r, c.db, g, names)}, "applied": false})
		return
	}
	if err := c.db.CreateCloudflareGrant(r.Context(), g); errors.Is(err, store.ErrCloudflareGrantExists) {
		writeCloudflareError(w, http.StatusConflict, "grant_exists", "this team already holds a grant on this scope; update it instead")
		return
	} else if err != nil {
		rt.internalError(w, "api: create cloudflare grant", err)
		return
	}
	rt.auditCloudflareGrant(r, "cloudflare.grant.create", g)
	writeJSON(w, http.StatusCreated, map[string]any{"grant": rt.cloudflareGrantWire(r, c.db, g, names)})
}

func (rt *Router) handlePatchCloudflareGrant(w http.ResponseWriter, r *http.Request) {
	c, ok := rt.cloudflareGrantCallerFor(w, r, AbilityWriteSensitive)
	if !ok {
		return
	}
	body, ok := decodeJSON[cloudflareGrantPatch](w, r, 1<<16)
	if !ok {
		return
	}
	g, found := rt.loadCloudflareGrantFor(w, r, c)
	if !found {
		return
	}
	var newExpiry *time.Time
	setExpiry := len(body.ExpiresAt) > 0
	if setExpiry && string(bytes.TrimSpace(body.ExpiresAt)) != "null" {
		var t time.Time
		if err := json.Unmarshal(body.ExpiresAt, &t); err != nil {
			writeCloudflareError(w, http.StatusBadRequest, "invalid_request", "invalid request body")
			return
		}
		newExpiry = &t
	}
	if _, ok := validateCloudflareGrantInput(w, g.Scope, body.Actions, false); !ok || !validCloudflareExpiry(w, newExpiry) {
		return
	}
	oldActions := slices.Clone(g.Actions)
	if len(body.Actions) > 0 {
		g.Actions = slices.Compact(slices.Sorted(slices.Values(body.Actions)))
	}
	if setExpiry {
		g.ExpiresAt = newExpiry
	}
	// Editing a grant also removes what it held, so a non-root editor must hold the old actions too.
	if !c.root {
		osc, _ := store.ParseCloudflareScope(g.Scope)
		if !rt.authorizeCloudflareGrantWrite(w, r, c, osc, oldActions, g.ExpiresAt) {
			return
		}
	}
	sc, _ := store.ParseCloudflareScope(g.Scope)
	if !rt.authorizeCloudflareGrantWrite(w, r, c, sc, g.Actions, g.ExpiresAt) {
		return
	}
	if err := c.db.UpdateCloudflareGrant(r.Context(), g); errors.Is(err, store.ErrCloudflareGrantNotFound) {
		writeCloudflareError(w, http.StatusNotFound, "not_found", "grant not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: update cloudflare grant", err)
		return
	}
	rt.auditCloudflareGrant(r, "cloudflare.grant.update", g)
	writeJSON(w, http.StatusOK, map[string]any{"grant": rt.cloudflareGrantWire(r, c.db, g, map[string]string{})})
}

func (rt *Router) handleDeleteCloudflareGrant(w http.ResponseWriter, r *http.Request) {
	c, ok := rt.cloudflareGrantCallerFor(w, r, AbilityWriteSensitive)
	if !ok {
		return
	}
	g, found := rt.loadCloudflareGrantFor(w, r, c)
	if !found {
		return
	}
	if !c.root && !cloudflareScopeShared(cloudflareSharedScopes(c.grants, time.Now().UTC()), g.Scope) {
		writeCloudflareError(w, http.StatusForbidden, "no_escalation", errCloudflareNeedsShare.Error())
		return
	}
	sc, _ := store.ParseCloudflareScope(g.Scope)
	if !rt.authorizeCloudflareGrantWrite(w, r, c, sc, g.Actions, g.ExpiresAt) {
		return
	}
	if err := c.db.DeleteCloudflareGrant(r.Context(), store.DefaultTeamID, g.ID); errors.Is(err, store.ErrCloudflareGrantNotFound) {
		writeCloudflareError(w, http.StatusNotFound, "not_found", "grant not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: delete cloudflare grant", err)
		return
	}
	rt.auditCloudflareGrant(r, "cloudflare.grant.delete", g)
	w.WriteHeader(http.StatusNoContent)
}

// loadCloudflareGrantFor loads a grant of the org. A caller with no share anywhere gets 404, so ids are not probeable.
func (rt *Router) loadCloudflareGrantFor(w http.ResponseWriter, r *http.Request, c cloudflareGrantCaller) (store.CloudflareGrant, bool) {
	if !c.root && len(cloudflareSharedScopes(c.grants, time.Now().UTC())) == 0 {
		writeCloudflareError(w, http.StatusForbidden, "no_escalation", errCloudflareNeedsShare.Error())
		return store.CloudflareGrant{}, false
	}
	g, err := c.db.GetCloudflareGrant(r.Context(), store.DefaultTeamID, r.PathValue("id"))
	if errors.Is(err, store.ErrCloudflareGrantNotFound) {
		writeCloudflareError(w, http.StatusNotFound, "not_found", "grant not found")
		return store.CloudflareGrant{}, false
	}
	if err != nil {
		rt.internalError(w, "api: load cloudflare grant", err)
		return store.CloudflareGrant{}, false
	}
	return g, true
}

type cloudflareEffective struct {
	Scope   string   `json:"scope"`
	Actions []string `json:"actions"`
}

func (rt *Router) handleGetCloudflareGrantsMe(w http.ResponseWriter, r *http.Request) {
	empty := map[string]any{"root": false, "effective": []cloudflareEffective{}}
	ptype, pid, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: cloudflare grants me: resolve caller", err)
		return
	}
	if hasAbility(abilities, AbilityRoot) {
		writeJSON(w, http.StatusOK, map[string]any{"root": true, "effective": []cloudflareEffective{}})
		return
	}
	db, ok := rt.cloudflareGrantStore()
	if !ok {
		writeJSON(w, http.StatusOK, empty)
		return
	}
	grants, err := rt.cloudflareGrantsFor(r.Context(), db, ptype, pid)
	if err != nil {
		rt.internalError(w, "api: cloudflare grants me: load grants", err)
		return
	}
	now := time.Now().UTC()
	byScope := map[string][]string{}
	for _, g := range grants {
		if g.ExpiresAt != nil && !now.Before(*g.ExpiresAt) {
			continue
		}
		for _, a := range g.Actions {
			if !slices.Contains(byScope[g.Scope], a) {
				byScope[g.Scope] = append(byScope[g.Scope], a)
			}
		}
	}
	eff := make([]cloudflareEffective, 0, len(byScope))
	for scope, actions := range byScope {
		slices.Sort(actions)
		eff = append(eff, cloudflareEffective{Scope: scope, Actions: actions})
	}
	sort.Slice(eff, func(i, j int) bool { return eff[i].Scope < eff[j].Scope })
	writeJSON(w, http.StatusOK, map[string]any{"root": false, "effective": eff})
}
