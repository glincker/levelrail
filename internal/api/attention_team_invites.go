package api

import (
	"log/slog"
	"net/http"
	"time"
)

// teamInviteCounts counts open invites of the teams the caller may manage, the same rule as listing them.
func (rt *Router) teamInviteCounts(r *http.Request, now time.Time) (pending, expired int) {
	// ref: 17bee66ffbd1
	db := rt.teamAdmin()
	if db == nil || rt.organizations == nil {
		return 0, 0
	}
	orgs, err := rt.organizations.ListOrganizations(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list teams failed", slog.String("error", err.Error()))
		return 0, 0
	}
	// resolved once: the caller's identity and scope do not depend on the team
	base, err := rt.resolveTeamCaller(r, "")
	if err != nil {
		rt.logger.Debug("api: attention feed: team caller", slog.String("error", err.Error()))
		return 0, 0
	}
	scope, ok := callerTeamScope(r.Context())
	if !ok {
		principalType, principalID, _, perr := rt.callerPrincipal(r)
		if perr == nil {
			scope, perr = rt.principalTeamScope(r.Context(), principalType, principalID)
		}
		if perr != nil {
			rt.logger.Debug("api: attention feed: team scope", slog.String("error", perr.Error()))
			return 0, 0
		}
	}
	for _, o := range orgs {
		caller := base
		if scope != nil {
			caller.role = scope.roleOfTeam(o.ID)
		}
		if !caller.canManage(o.ID) {
			continue
		}
		invites, err := db.ListTeamInvites(r.Context(), o.ID)
		if err != nil {
			rt.logger.Warn("api: attention feed: list team invites failed", slog.String("error", err.Error()))
			continue
		}
		for _, inv := range invites {
			switch {
			case inv.AcceptedAt != nil || inv.RevokedAt != nil:
			case now.Before(inv.ExpiresAt):
				pending++
			default:
				expired++
			}
		}
	}
	return pending, expired
}
