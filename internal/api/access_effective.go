package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sort"

	"github.com/glincker/levelrail/internal/store"
)

// effectiveAbilities are the abilities the matrix evaluates per project and
// app; root is instance wide and shown only on the subject.
var effectiveAbilities = []string{AbilityRead, AbilityDeploy, AbilityWrite, AbilityReadSensitive, AbilityWriteSensitive}

type effectiveDenial struct {
	Ability string `json:"ability"`
	Reason  string `json:"reason"`
}

type effectiveApp struct {
	Name      string            `json:"name"`
	Abilities []string          `json:"abilities"`
	Denied    []effectiveDenial `json:"denied"`
}

type effectiveProject struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	TeamID    string         `json:"team_id"`
	Role      string         `json:"role"`
	Abilities []string       `json:"abilities"`
	Why       string         `json:"why"`
	Apps      []effectiveApp `json:"apps"`
}

type effectiveSubject struct {
	Kind      string   `json:"kind"`
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Revoked   bool     `json:"revoked,omitempty"`
	Abilities []string `json:"abilities"`
}

type effectiveAccessResponse struct {
	Subject  effectiveSubject   `json:"subject"`
	Teams    []accessTeam       `json:"teams"`
	Policies []accessPolicy     `json:"policies"`
	Projects []effectiveProject `json:"projects"`
}

// effectiveSubjectInfo is one subject resolved for evaluation.
type effectiveSubjectInfo struct {
	principalType string
	subject       effectiveSubject
	// teams are the teams the subject belongs to or is scoped to.
	teams map[string]string
	// teamScoped is false for a principal with no team limit.
	teamScoped bool
	// limitTeam is the team a limited token is pinned to; non-root views hide the owner's other teams.
	limitTeam string
}

func (rt *Router) loadEffectiveSubject(ctx context.Context, userID, tokenID string) (effectiveSubjectInfo, error) {
	// ref: 4a45df418d43
	db := rt.teamAdmin()
	if tokenID != "" {
		rec, err := rt.tokens.GetAPITokenByID(ctx, tokenID)
		if err != nil {
			return effectiveSubjectInfo{}, err
		}
		info := effectiveSubjectInfo{principalType: store.PrincipalTypeToken, teams: map[string]string{},
			subject: effectiveSubject{Kind: "token", ID: rec.ID, Name: rec.Name, Revoked: rec.RevokedAt != nil, Abilities: nonNil(rt.clampToOwnerAbilities(ctx, rec.OwnerUserID, rec.Abilities))}}
		if rec.RevokedAt != nil {
			info.subject.Abilities = []string{}
		}
		if db == nil {
			return info, nil
		}
		if rec.OwnerUserID != "" {
			if info.teams, err = db.UserTeamRoles(ctx, rec.OwnerUserID); err != nil {
				return effectiveSubjectInfo{}, err
			}
		}
		if lim, err := db.GetAPITokenScope(ctx, rec.ID); err != nil {
			return effectiveSubjectInfo{}, err
		} else if lim != nil && lim.TeamID != systemTokenTeamID {
			info.teams[lim.TeamID] = lim.Role
			info.limitTeam = lim.TeamID
		}
		return info, nil
	}
	u, err := rt.auth.GetUserByID(ctx, userID)
	if err != nil {
		return effectiveSubjectInfo{}, err
	}
	info := effectiveSubjectInfo{principalType: store.PrincipalTypeUser, teams: map[string]string{},
		subject: effectiveSubject{Kind: "user", ID: u.ID, Name: u.Email, Abilities: nonNil(u.Abilities)}}
	if db != nil {
		if info.teams, err = db.UserTeamRoles(ctx, u.ID); err != nil {
			return effectiveSubjectInfo{}, err
		}
	}
	return info, nil
}

// effectiveVisibleTeams returns the teams the caller may inspect, or all=true
// for an instance admin. A non-admin caller gets none, so the handler answers 403.
func effectiveVisibleTeams(ctx context.Context, abilities []string, subjectTeams map[string]string) (teams map[string]bool, all bool) {
	scope, ok := callerTeamScope(ctx)
	if !ok {
		return nil, false
	}
	if scope == nil {
		return nil, hasAbility(abilities, AbilityRoot)
	}
	if scope.projectID != "" {
		return nil, false
	}
	out := map[string]bool{}
	for id, role := range scope.roles {
		if id != store.DefaultTeamID && store.TeamRoleAtLeast(role, store.TeamRoleAdmin) {
			if _, in := subjectTeams[id]; in {
				out[id] = true
			}
		}
	}
	return out, false
}

// handleEffectiveAccess shows what one user or token can do per project and app, and why.
// It runs the same scope and policy evaluation as the gate, so the answer
// cannot drift from what a request would actually get.
func (rt *Router) handleEffectiveAccess(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	userID, tokenID := r.URL.Query().Get("user"), r.URL.Query().Get("token")
	if (userID == "") == (tokenID == "") {
		writeError(w, http.StatusBadRequest, "pass exactly one of user or token")
		return
	}
	_, _, callerAbilities, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: effective access: caller", err)
		return
	}
	_, callerRoot := effectiveVisibleTeams(ctx, callerAbilities, nil)
	if !callerRoot && rt.teamAdmin() == nil {
		writeError(w, http.StatusForbidden, "only an instance admin or a team admin can view another account's access")
		return
	}
	info, err := rt.loadEffectiveSubject(ctx, userID, tokenID)
	if errors.Is(err, store.ErrUserNotFound) || errors.Is(err, store.ErrAPITokenNotFound) {
		// A team admin gets the same answer as for an out of reach subject.
		if callerRoot {
			writeError(w, http.StatusNotFound, "no such user or token")
		} else {
			writeError(w, http.StatusForbidden, "only an instance admin or an admin of the subject's team can view its access")
		}
		return
	}
	if err != nil {
		rt.internalError(w, "api: effective access: subject", err)
		return
	}
	visible, all := effectiveVisibleTeams(ctx, callerAbilities, info.teams)
	if !all && len(visible) == 0 {
		writeError(w, http.StatusForbidden, "only an instance admin or an admin of the subject's team can view its access")
		return
	}
	out, err := rt.buildEffectiveAccess(ctx, info, visible, all)
	if err != nil {
		rt.internalError(w, "api: effective access: build", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) buildEffectiveAccess(ctx context.Context, info effectiveSubjectInfo, visible map[string]bool, all bool) (effectiveAccessResponse, error) {
	out := effectiveAccessResponse{Subject: info.subject, Teams: []accessTeam{}, Policies: []accessPolicy{}, Projects: []effectiveProject{}}
	policies, err := rt.policies.ListPoliciesForPrincipal(ctx, info.principalType, info.subject.ID)
	if err != nil {
		return out, err
	}
	// Policy names are an instance-wide detail, so only root sees the list.
	if all {
		for _, p := range policies {
			out.Policies = append(out.Policies, accessPolicy{ID: p.ID, Name: p.Name, Description: p.Description})
		}
	}
	hidden := func(team string) bool { return !all && info.limitTeam != "" && team != info.limitTeam }
	scope, err := rt.principalTeamScope(ctx, info.principalType, info.subject.ID)
	if err != nil {
		return out, err
	}
	teamNames := map[string]string{}
	if rt.organizations != nil {
		orgs, err := rt.organizations.ListOrganizations(ctx)
		if err != nil {
			return out, err
		}
		for _, o := range orgs {
			teamNames[o.ID] = o.Name
		}
	}
	for id, role := range info.teams {
		if (all || visible[id]) && !hidden(id) {
			out.Teams = append(out.Teams, accessTeam{ID: id, Name: teamNames[id], Role: role})
		}
	}
	sort.Slice(out.Teams, func(i, j int) bool { return out.Teams[i].ID < out.Teams[j].ID })
	db := rt.teamDB()
	if db == nil || rt.projects == nil {
		return out, nil
	}
	projects, err := rt.projects.ListProjects(ctx)
	if err != nil {
		return out, err
	}
	teamOf, err := db.ProjectTeams(ctx)
	if err != nil {
		return out, err
	}
	owners, err := db.OwnersOfApps(ctx)
	if err != nil {
		return out, err
	}
	appsOf := map[string][]string{}
	for name, o := range owners {
		if o != nil {
			appsOf[o.ProjectID] = append(appsOf[o.ProjectID], name)
		}
	}
	for _, p := range projects {
		team := teamOf[p.ID]
		if (!all && !visible[team]) || hidden(team) {
			continue
		}
		ep := rt.effectiveProjectFor(scope, info, p, team, teamNames[team])
		names := appsOf[p.ID]
		sort.Strings(names)
		for _, name := range names {
			app, err := rt.effectiveAppFor(ctx, scope, info, policies, owners[name], name)
			if err != nil {
				return out, err
			}
			ep.Apps = append(ep.Apps, app)
		}
		out.Projects = append(out.Projects, ep)
	}
	sort.Slice(out.Projects, func(i, j int) bool { return out.Projects[i].ID < out.Projects[j].ID })
	return out, nil
}

func (rt *Router) effectiveProjectFor(scope *teamScope, info effectiveSubjectInfo, p store.Project, team, teamName string) effectiveProject {
	ep := effectiveProject{ID: p.ID, Name: p.Name, TeamID: team, Abilities: []string{}, Apps: []effectiveApp{}}
	role := scope.roleFor(&store.ResourceOwner{TeamID: team, ProjectID: p.ID})
	ep.Role = role
	switch {
	case scope == nil:
		ep.Why = "instance admin or system principal: no team limit"
		ep.Abilities = filterEffective(info.subject.Abilities)
	case role == "":
		ep.Why = "not a member of team " + teamLabel(team, teamName) + ", or the token is limited to another team or project"
	default:
		ep.Why = "role " + role + " in team " + teamLabel(team, teamName)
		if info.subject.Kind == "token" {
			ep.Why += ", capped by the token ability list"
		}
		ep.Abilities = filterEffective(capAbilities(info.subject.Abilities, team, role))
	}
	return ep
}

func teamLabel(id, name string) string {
	if name != "" {
		return name
	}
	return id
}

func filterEffective(abilities []string) []string {
	out := []string{}
	for _, a := range effectiveAbilities {
		if hasAbility(abilities, a) {
			out = append(out, a)
		}
	}
	return out
}

// effectiveAppFor asks the gate's own resource decision per ability, then
// explains a denial from the cheaper team and ability layers beneath it.
func (rt *Router) effectiveAppFor(ctx context.Context, scope *teamScope, info effectiveSubjectInfo, policies []store.Policy, owner *store.ResourceOwner, name string) (effectiveApp, error) {
	app := effectiveApp{Name: name, Abilities: []string{}, Denied: []effectiveDenial{}}
	info.teamScoped = scope != nil
	role := scope.roleFor(owner)
	base := capAbilities(info.subject.Abilities, owner.TeamID, role)
	if scope == nil {
		base = info.subject.Abilities
	}
	for _, ability := range effectiveAbilities {
		allowed, hidden, err := rt.authorizeResourceInEnvironment(ctx, info.principalType, info.subject.ID, info.subject.Abilities, policies, ability, resourcePrefixApp+name)
		if err != nil {
			return app, err
		}
		if allowed && !hidden {
			app.Abilities = append(app.Abilities, ability)
			continue
		}
		app.Denied = append(app.Denied, effectiveDenial{Ability: ability, Reason: denialReason(info, ability, role, base, hidden)})
	}
	return app, nil
}

func denialReason(info effectiveSubjectInfo, ability, role string, base []string, hidden bool) string {
	switch {
	case role == "" && info.teamScoped:
		return "outside the subject's teams or project scope"
	case hidden:
		return "hidden by an environment visibility rule"
	case !hasAbility(info.subject.Abilities, ability):
		return "the " + info.subject.Kind + " does not hold the " + ability + " ability"
	case !slices.Contains(base, ability):
		return "team role " + role + " does not grant " + ability
	}
	return "denied by an attached policy or protected environment rule"
}
