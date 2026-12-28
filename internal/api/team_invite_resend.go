package api

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// handleResendTeamInvite gives a pending or expired invite a new link with the
// same terms. The old link stops working.
func (rt *Router) handleResendTeamInvite(w http.ResponseWriter, r *http.Request) {
	// ref: 0f3ad82cf385
	teamID, inviteID := r.PathValue("id"), r.PathValue("invite")
	caller, err := rt.resolveTeamCaller(r, teamID)
	if err != nil {
		rt.internalError(w, "api: resend team invite: caller", err)
		return
	}
	if !caller.canManage(teamID) {
		writeError(w, http.StatusForbidden, manageDeniedMessage(teamID))
		return
	}
	invites, err := rt.teamAdmin().ListTeamInvites(r.Context(), teamID)
	if err != nil {
		rt.internalError(w, "api: resend team invite: list", err)
		return
	}
	i := slices.IndexFunc(invites, func(v store.TeamInvite) bool {
		return v.ID == inviteID && v.AcceptedAt == nil && v.RevokedAt == nil
	})
	if i < 0 {
		writeError(w, http.StatusNotFound, "no pending or expired invite with that id")
		return
	}
	inv := invites[i]
	if !caller.mayAssign(inv.Role) {
		writeError(w, http.StatusForbidden, "an admin can only invite developers and viewers")
		return
	}
	plain, err := randomToken()
	if err != nil {
		rt.internalError(w, "api: resend team invite: token", err)
		return
	}
	// The same lifetime again, never longer than the current limit.
	hours := int(inv.ExpiresAt.Sub(inv.CreatedAt).Round(time.Hour) / time.Hour)
	now := time.Now()
	// The new link is checked against whoever sent it.
	inv.CreatedBy = caller.userID
	if inv.IssuerTokenID, err = rt.inviteIssuerToken(r, caller.userID); err != nil {
		rt.internalError(w, "api: resend team invite: issuer", err)
		return
	}
	inv.TokenHash, inv.CreatedAt, inv.ExpiresAt = hashToken(plain), now, now.Add(rt.teamInviteTTL(r.Context(), max(hours, 1)))
	if err := rt.teamAdmin().RenewTeamInvite(r.Context(), inv); err != nil {
		if errors.Is(err, store.ErrTeamInviteInvalid) {
			writeError(w, http.StatusNotFound, "no pending or expired invite with that id")
			return
		}
		rt.internalError(w, "api: resend team invite", err)
		return
	}
	rt.recordTeamEvent(r, teamID, caller.userID, "invite.resent", inviteSubject(inv), inv.Role)
	out := toTeamInviteResource(inv, now)
	out.Token = plain
	out.Link = rt.teamInviteLink(r, plain)
	out.EmailQueued = rt.queueTeamInviteEmail(r, inv, plain)
	writeJSON(w, http.StatusOK, out)
}
