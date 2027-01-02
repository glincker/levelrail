package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/identity"
	"github.com/glincker/levelrail/internal/mailtemplates"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// teamInviteTTL is the runtime setting's lifetime, or a shorter requested one.
func (rt *Router) teamInviteTTL(ctx context.Context, requestedHours int) time.Duration {
	ttl := 7 * 24 * time.Hour
	if rs := rt.RuntimeSettings(); rs != nil {
		if d := rs.Duration(ctx, runtimesettings.KeyTeamsInviteTTL); d > 0 {
			ttl = d
		}
	}
	if requestedHours > 0 && time.Duration(requestedHours)*time.Hour < ttl {
		return time.Duration(requestedHours) * time.Hour
	}
	return ttl
}

type teamInviteResource struct {
	ID         string   `json:"id"`
	TeamID     string   `json:"team_id"`
	Email      string   `json:"email"`
	Role       string   `json:"role"`
	CreatedAt  string   `json:"created_at"`
	ExpiresAt  string   `json:"expires_at"`
	AcceptedAt *string  `json:"accepted_at,omitempty"`
	RevokedAt  *string  `json:"revoked_at,omitempty"`
	ProjectIDs []string `json:"project_ids,omitempty"`
	Status     string   `json:"status"`
	// Token and Link are returned once, on creation only.
	Token string `json:"token,omitempty"`
	Link  string `json:"link,omitempty"`
	// EmailQueued is set on creation when the invite link is being mailed.
	EmailQueued bool `json:"email_queued,omitempty"`
}

func toTeamInviteResource(inv store.TeamInvite, now time.Time) teamInviteResource {
	out := teamInviteResource{ID: inv.ID, TeamID: inv.TeamID, Email: inv.Email, Role: inv.Role,
		ProjectIDs: inv.ProjectIDs, CreatedAt: inv.CreatedAt.UTC().Format(time.RFC3339), ExpiresAt: inv.ExpiresAt.UTC().Format(time.RFC3339)}
	switch {
	case inv.AcceptedAt != nil:
		s := inv.AcceptedAt.UTC().Format(time.RFC3339)
		out.AcceptedAt, out.Status = &s, "accepted"
	case inv.RevokedAt != nil:
		s := inv.RevokedAt.UTC().Format(time.RFC3339)
		out.RevokedAt, out.Status = &s, "revoked"
	case !now.Before(inv.ExpiresAt):
		out.Status = "expired"
	default:
		out.Status = "pending"
	}
	return out
}

// handleListTeamInvites handles GET /api/v1/teams/{id}/invites.
func (rt *Router) handleListTeamInvites(w http.ResponseWriter, r *http.Request) {
	teamID := r.PathValue("id")
	caller, err := rt.resolveTeamCaller(r, teamID)
	if err != nil {
		rt.internalError(w, "api: list team invites: caller", err)
		return
	}
	if !caller.canManage(teamID) {
		writeError(w, http.StatusForbidden, manageDeniedMessage(teamID))
		return
	}
	invites, err := rt.teamAdmin().ListTeamInvites(r.Context(), teamID)
	if err != nil {
		rt.internalError(w, "api: list team invites", err)
		return
	}
	now := time.Now()
	out := make([]teamInviteResource, 0, len(invites))
	for _, inv := range invites {
		out = append(out, toTeamInviteResource(inv, now))
	}
	writeJSON(w, http.StatusOK, out)
}

type createTeamInviteRequest struct {
	Email          string `json:"email"`
	Role           string `json:"role"`
	ExpiresInHours int    `json:"expires_in_hours"`
	// ProjectIDs picks the landing project only (the first one); the role applies to the whole team.
	ProjectIDs []string `json:"project_ids"`
}

// inviteProjectsProblem checks every project belongs to the team and that the
// caller holds at least the invited role on it, so an invite never grants above the inviter.
func (rt *Router) inviteProjectsProblem(ctx context.Context, teamID, role string, ids []string) (int, string) {
	db := rt.teamDB()
	scope, _ := callerTeamScope(ctx)
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			return http.StatusBadRequest, "project_ids lists " + id + " twice"
		}
		seen[id] = true
		if db == nil {
			return http.StatusBadRequest, "projects are not available"
		}
		owner, err := db.TeamOfProject(ctx, id)
		if err != nil || owner != teamID {
			return http.StatusBadRequest, "project " + id + " is not in this team"
		}
		if scope != nil && !store.TeamRoleAtLeast(scope.roleFor(&store.ResourceOwner{TeamID: teamID, ProjectID: id}), role) {
			return http.StatusForbidden, "you do not hold the " + role + " role on project " + id
		}
	}
	return 0, ""
}

// handleCreateTeamInvite handles POST /api/v1/teams/{id}/invites. An empty
// email makes a link anyone holding it can redeem once. project_ids sets the
// landing project only; the role applies to the whole team.
func (rt *Router) handleCreateTeamInvite(w http.ResponseWriter, r *http.Request) {
	teamID := r.PathValue("id")
	var req createTeamInviteRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.Email = identity.NormalizeEmail(req.Email)
	if req.Email != "" {
		if _, err := identity.ValidateEmail(req.Email); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if req.Role == store.TeamRoleOwner || !store.ValidTeamRole(req.Role) {
		writeError(w, http.StatusBadRequest, "role must be admin, developer or viewer; use transfer to make an owner")
		return
	}
	if req.Email != "" && !strings.Contains(req.Email, "@") {
		writeError(w, http.StatusBadRequest, "email is not valid")
		return
	}
	caller, err := rt.resolveTeamCaller(r, teamID)
	if err != nil {
		rt.internalError(w, "api: create team invite: caller", err)
		return
	}
	if !caller.canManage(teamID) {
		writeError(w, http.StatusForbidden, manageDeniedMessage(teamID))
		return
	}
	if !caller.mayAssign(req.Role) {
		writeError(w, http.StatusForbidden, "an admin can only invite developers and viewers")
		return
	}
	if status, msg := rt.inviteProjectsProblem(r.Context(), teamID, req.Role, req.ProjectIDs); status != 0 {
		writeError(w, status, msg)
		return
	}
	if held, err := rt.inviteeRole(r.Context(), teamID, req.Email); err != nil {
		rt.internalError(w, "api: create team invite: check membership", err)
		return
	} else if held != "" {
		writeError(w, http.StatusConflict, req.Email+" is already a member of this team as "+held+"; change the role in the member list instead")
		return
	}
	plain, err := randomToken()
	if err != nil {
		rt.internalError(w, "api: create team invite: token", err)
		return
	}
	id, err := randomOpaqueID("tinv_")
	if err != nil {
		rt.internalError(w, "api: create team invite: id", err)
		return
	}
	issuerToken, err := rt.inviteIssuerToken(r, caller.userID)
	if err != nil {
		rt.internalError(w, "api: create team invite: issuer", err)
		return
	}
	now := time.Now()
	inv := store.TeamInvite{IssuerTokenID: issuerToken, ID: id, TeamID: teamID, Email: req.Email, Role: req.Role, TokenHash: hashToken(plain),
		CreatedBy: caller.userID, CreatedAt: now, ExpiresAt: now.Add(rt.teamInviteTTL(r.Context(), req.ExpiresInHours)), ProjectIDs: req.ProjectIDs}
	if err := rt.teamAdmin().CreateTeamInvite(r.Context(), inv); err != nil {
		rt.internalError(w, "api: create team invite", err)
		return
	}
	rt.recordTeamEvent(r, teamID, caller.userID, "invite.created", inviteSubject(inv), req.Role)
	out := toTeamInviteResource(inv, now)
	out.Token = plain
	out.Link = rt.teamInviteLink(r, plain)
	out.EmailQueued = rt.queueTeamInviteEmail(r, inv, plain)
	writeJSON(w, http.StatusCreated, out)
}

// inviteeRole is the role the account with email already holds in the team,
// empty when there is no such account or membership.
func (rt *Router) inviteeRole(ctx context.Context, teamID, email string) (string, error) {
	if email == "" {
		return "", nil
	}
	u, err := rt.auth.GetUserByEmail(ctx, email)
	if errors.Is(err, store.ErrUserNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	role, err := rt.teamAdmin().TeamMemberRole(ctx, teamID, u.ID)
	if errors.Is(err, store.ErrTeamMemberNotFound) {
		return "", nil
	}
	return role, err
}

func inviteSubject(inv store.TeamInvite) string {
	if inv.Email == "" {
		return "link " + inv.ID
	}
	return inv.Email
}

// teamInviteLink is returned only to the creator, so their own address may complete it.
func (rt *Router) teamInviteLink(r *http.Request, token string) string {
	return linkForCaller(r, teamInviteURL(rt.emailLinkBase(r.Context()), token))
}

// teamInviteURL keeps the token in the fragment so no log or Referer sees it.
func teamInviteURL(base, token string) string {
	return base + "/accept-team-invite#token=" + token
}

type teamInviteMailLimits struct{ recipient, team *apiRateLimiter }

// allowTeamInviteMail spends one send from the recipient's and the team's daily budget, or neither.
func (rt *Router) allowTeamInviteMail(teamID, email string) bool {
	rt.teamInviteMailOnce.Do(func() {
		limiter := func(key string) *apiRateLimiter {
			l := newWindowRateLimiter(runtimesettings.ClampLimit(key, 0), 24*time.Hour)
			if rt.runtimeSettings != nil {
				rt.limitSource(l, key)
			}
			return l
		}
		rt.teamInviteMail = teamInviteMailLimits{recipient: limiter(runtimesettings.KeyTeamsInviteMailPerRecipient), team: limiter(runtimesettings.KeyTeamsInviteMailPerTeam)}
	})
	l := rt.teamInviteMail
	if ok, _ := l.recipient.allow(email); !ok {
		return false
	}
	if ok, _ := l.team.allow(teamID); !ok {
		l.recipient.refund(email)
		return false
	}
	return true
}

// otherPendingTeamInvite reports an older usable invite to the same address, so repeats never mail it again.
func (rt *Router) otherPendingTeamInvite(ctx context.Context, inv store.TeamInvite) (bool, error) {
	invites, err := rt.teamAdmin().ListTeamInvites(ctx, inv.TeamID)
	if err != nil {
		return false, err
	}
	for _, o := range invites {
		if o.ID != inv.ID && o.AcceptedAt == nil && o.RevokedAt == nil && inv.CreatedAt.Before(o.ExpiresAt) && strings.EqualFold(o.Email, inv.Email) {
			return true, nil
		}
	}
	return false, nil
}

// queueTeamInviteEmail mails the link in the background. A bare path is useless in mail, so no base means no send.
// Only a signed-in person may send: a token could otherwise use the instance mailer unattended.
func (rt *Router) queueTeamInviteEmail(r *http.Request, inv store.TeamInvite, token string) bool {
	ctx := r.Context()
	base := rt.emailLinkBase(ctx)
	if inv.Email == "" || base == "" || !rt.signedInUserSession(r) || !rt.emailReady(ctx) {
		return false
	}
	pending, err := rt.otherPendingTeamInvite(ctx, inv)
	if err != nil {
		rt.logger.Error("api: create team invite: check pending invites failed", slog.String("error", err.Error()), slog.String("invite_id", inv.ID))
		return false
	}
	if pending || !rt.allowTeamInviteMail(inv.TeamID, inv.Email) {
		return false
	}
	ttl := inv.ExpiresAt.Sub(inv.CreatedAt)
	expires := fmt.Sprintf("%d days", int(ttl.Hours()/24))
	if ttl < 48*time.Hour {
		expires = fmt.Sprintf("%d hours", int(ttl.Hours()))
	}
	vals := map[string]string{"invite_link": teamInviteURL(base, token), "expires_in": expires}
	go func() { //nolint:gosec // outlives the request, like the instance invite send
		sendCtx, cancel := context.WithTimeout(context.Background(), inviteSendTimeout)
		defer cancel()
		if err := rt.sendMailEvent(sendCtx, mailtemplates.EventUserInvite, inv.Email, vals); err != nil {
			rt.logger.Error("api: create team invite: send email failed", slog.String("error", err.Error()), slog.String("invite_id", inv.ID))
		}
	}()
	return true
}

// handleRevokeTeamInvite handles DELETE /api/v1/teams/{id}/invites/{invite}.
func (rt *Router) handleRevokeTeamInvite(w http.ResponseWriter, r *http.Request) {
	teamID, inviteID := r.PathValue("id"), r.PathValue("invite")
	caller, err := rt.resolveTeamCaller(r, teamID)
	if err != nil {
		rt.internalError(w, "api: revoke team invite: caller", err)
		return
	}
	if !caller.canManage(teamID) {
		writeError(w, http.StatusForbidden, manageDeniedMessage(teamID))
		return
	}
	if err := rt.teamAdmin().RevokeTeamInvite(r.Context(), teamID, inviteID, time.Now()); err != nil {
		if errors.Is(err, store.ErrTeamInviteInvalid) {
			writeError(w, http.StatusNotFound, "no pending invite with that id")
			return
		}
		rt.internalError(w, "api: revoke team invite", err)
		return
	}
	rt.recordTeamEvent(r, teamID, caller.userID, "invite.revoked", inviteID, "")
	w.WriteHeader(http.StatusNoContent)
}

type acceptTeamInviteRequest struct {
	Token       string `json:"token"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Password    string `json:"password"`
}

type acceptTeamInviteResponse struct {
	TeamID     string   `json:"team_id"`
	Role       string   `json:"role"`
	Email      string   `json:"email"`
	ProjectIDs []string `json:"project_ids,omitempty"`
}

// handleAcceptTeamInvite handles POST /api/v1/team-invites/accept. A signed
// in user joins the team; anyone else creates an account in that team only.
// Authenticated by the single-use token; every failure looks the same.
func (rt *Router) handleAcceptTeamInvite(w http.ResponseWriter, r *http.Request) {
	if !rt.allowTokenRedeem(w, r, "team-invite-accept") {
		return
	}
	db := rt.teamAdmin()
	var req acceptTeamInviteRequest
	if err := decodeJSONBody(r, &req); err != nil || req.Token == "" || db == nil {
		writeError(w, http.StatusBadRequest, "token is required")
		return
	}
	hash := hashToken(req.Token)
	inv, err := db.GetTeamInviteByHash(r.Context(), hash)
	if err != nil || inv.AcceptedAt != nil || inv.RevokedAt != nil || !time.Now().Before(inv.ExpiresAt) {
		writeError(w, http.StatusBadRequest, store.ErrTeamInviteInvalid.Error())
		return
	}
	if ok, err := rt.teamIssuerStillAllowed(r.Context(), inv); err != nil {
		rt.internalError(w, "api: accept team invite: check issuer", err)
		return
	} else if !ok {
		writeError(w, http.StatusBadRequest, store.ErrTeamInviteInvalid.Error())
		return
	}
	sessionUser, signedIn := rt.acceptingUserID(r)
	if !signedIn && rt.refuseInsecureLogin(w, r) {
		return
	}
	if status, msg := rt.precheckAccepter(r, inv, req, signedIn); status != 0 {
		writeError(w, status, msg)
		return
	}
	// Claimed before any account or membership exists, so a replay racing the
	// first use can never add a second person.
	if _, err := db.ClaimTeamInvite(r.Context(), hash, sessionUser, time.Now()); err != nil {
		writeError(w, http.StatusBadRequest, store.ErrTeamInviteInvalid.Error())
		return
	}
	user, status, msg := rt.inviteAccepter(r, inv, req)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	role := inv.Role
	if user.created {
		// Audited before the session step so a session failure cannot leave a created account without a row.
		rt.recordAuthAudit(r, user.ID, accountEventTeamInviteAccepted, http.StatusOK, map[string]string{"team_id": inv.TeamID, "role": inv.Role})
		if err := rt.establishSession(w, r, user.User); err != nil {
			rt.internalError(w, "api: accept team invite: session", err)
			return
		}
	} else if err := db.AddTeamMember(r.Context(), inv.TeamID, user.ID, inv.Role); errors.Is(err, store.ErrTeamMemberExists) {
		// An invite never changes an existing role, so report the one really held.
		if role, err = db.TeamMemberRole(r.Context(), inv.TeamID, user.ID); err != nil {
			rt.writeMembershipError(w, "accept team invite", err)
			return
		}
	} else if err != nil {
		rt.writeMembershipError(w, "accept team invite", err)
		return
	}
	rt.recordTeamEvent(r, inv.TeamID, user.ID, "invite.accepted", user.Email, role)
	if !user.created {
		rt.recordAuthAudit(r, user.ID, accountEventTeamInviteAccepted, http.StatusOK, map[string]string{"team_id": inv.TeamID, "role": role})
	}
	if user.created && len(inv.ProjectIDs) > 0 {
		rt.landOnInviteProject(r.Context(), user.ID, inv.ProjectIDs[0])
	}
	writeJSON(w, http.StatusOK, acceptTeamInviteResponse{TeamID: inv.TeamID, Role: role, Email: user.Email, ProjectIDs: inv.ProjectIDs})
}

// inviteIssuerToken is the sending token's id when there is no owner to record instead.
func (rt *Router) inviteIssuerToken(r *http.Request, userID string) (string, error) {
	if userID != "" {
		return "", nil
	}
	principalType, principalID, _, err := rt.callerPrincipal(r)
	if err != nil || principalType != store.PrincipalTypeToken {
		return "", err
	}
	return principalID, nil
}

// teamIssuerStillAllowed applies the create-time role rules again, as the sender's access can
// change while the link is pending. An invite with no recorded sender is refused.
func (rt *Router) teamIssuerStillAllowed(ctx context.Context, inv store.TeamInvite) (bool, error) {
	principalType, principalID := store.PrincipalTypeUser, inv.CreatedBy
	var abilities []string
	switch {
	case inv.CreatedBy != "":
		u, err := rt.auth.GetUserByID(ctx, inv.CreatedBy)
		if errors.Is(err, store.ErrUserNotFound) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("load invite issuer: %w", err)
		}
		disabled, err := rt.readAccountDisabled(ctx, u.ID)
		if err != nil || disabled {
			return false, err
		}
		abilities = u.Abilities
	case inv.IssuerTokenID != "":
		rec, err := rt.tokens.GetAPITokenByID(ctx, inv.IssuerTokenID)
		if errors.Is(err, store.ErrAPITokenNotFound) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("load invite token: %w", err)
		}
		if rec.RevokedAt != nil || (rec.ExpiresAt != nil && !rec.ExpiresAt.After(time.Now())) {
			return false, nil
		}
		principalType, principalID, abilities = store.PrincipalTypeToken, rec.ID, rec.Abilities
	default:
		return false, nil
	}
	scope, err := rt.principalTeamScope(ctx, principalType, principalID)
	if err != nil {
		return false, fmt.Errorf("issuer team scope: %w", err)
	}
	issuer := teamCaller{root: scope == nil && hasAbility(abilities, AbilityRoot), role: store.TeamRoleOwner}
	if scope != nil {
		issuer.role = scope.roleOfTeam(inv.TeamID)
	}
	return issuer.canManage(inv.TeamID) && issuer.mayAssign(inv.Role), nil
}

// precheckAccepter rejects a request that could never succeed before the
// invite is spent on it.
func (rt *Router) precheckAccepter(r *http.Request, inv store.TeamInvite, req acceptTeamInviteRequest, signedIn bool) (int, string) {
	if signedIn {
		userID, _ := rt.acceptingUserID(r)
		u, err := rt.auth.GetUserByID(r.Context(), userID)
		if err != nil {
			return http.StatusUnauthorized, "authentication required"
		}
		if inv.Email != "" && !strings.EqualFold(inv.Email, u.Email) {
			return http.StatusBadRequest, store.ErrTeamInviteInvalid.Error()
		}
		return 0, ""
	}
	email := inv.Email
	if email == "" {
		email = identity.NormalizeEmail(req.Email)
	}
	if email == "" || !strings.Contains(email, "@") {
		return http.StatusBadRequest, "email is required"
	}
	if msg := rt.passwordProblem(r.Context(), "password", req.Password, email, req.DisplayName); msg != "" {
		return http.StatusBadRequest, msg
	}
	if _, err := rt.auth.GetUserByEmail(r.Context(), email); err == nil {
		return http.StatusConflict, "an account with this email exists; sign in first, then open the invite link again"
	}
	return 0, ""
}

// acceptingUserID is the signed in user, or the owner of a live bearer token,
// so the CLI can accept an invite for its own account.
func (rt *Router) acceptingUserID(r *http.Request) (string, bool) {
	if id, ok := rt.currentSessionUserID(r); ok {
		return id, true
	}
	raw, ok := bearerToken(r)
	if !ok {
		return "", false
	}
	rec, err := rt.lookupBearerToken(r.Context(), raw)
	if err != nil || rec.RevokedAt != nil || rec.OwnerUserID == "" || (rec.ExpiresAt != nil && time.Now().After(*rec.ExpiresAt)) {
		return "", false
	}
	if gone, gerr := rt.tokenOwnerGone(r.Context(), rec); gerr != nil || gone {
		return "", false
	}
	// This route runs outside requireAbility, so the stack gate never sees it.
	if rt.tokenStackScoped(r.Context(), rec.ID) || rt.tokenSiteScoped(r.Context(), rec.ID) {
		return "", false
	}
	return rec.OwnerUserID, true
}

type accepter struct {
	store.User
	created bool
}

// inviteAccepter resolves who redeems an invite: the signed in user, or a new
// account created straight into the invite's team. An email bound invite
// only accepts that email.
func (rt *Router) inviteAccepter(r *http.Request, inv store.TeamInvite, req acceptTeamInviteRequest) (accepter, int, string) {
	if userID, ok := rt.acceptingUserID(r); ok {
		u, err := rt.auth.GetUserByID(r.Context(), userID)
		if err != nil {
			return accepter{}, http.StatusUnauthorized, "authentication required"
		}
		if inv.Email != "" && !strings.EqualFold(inv.Email, u.Email) {
			return accepter{}, http.StatusBadRequest, store.ErrTeamInviteInvalid.Error()
		}
		return accepter{User: *u}, 0, ""
	}
	email := inv.Email
	if email == "" {
		email = identity.NormalizeEmail(req.Email)
	}
	if email == "" || !strings.Contains(email, "@") {
		return accepter{}, http.StatusBadRequest, "email is required"
	}
	if msg := rt.passwordProblem(r.Context(), "password", req.Password, email, req.DisplayName); msg != "" {
		return accepter{}, http.StatusBadRequest, msg
	}
	if _, err := rt.auth.GetUserByEmail(r.Context(), email); err == nil {
		return accepter{}, http.StatusConflict, "an account with this email exists; sign in first, then open the invite link again"
	}
	u, err := rt.createLocalUserInTeam(r.Context(), email, req.DisplayName, req.Password, store.TeamRoleAbilities(inv.Role), inv.TeamID, inv.Role)
	if errors.Is(err, store.ErrUserEmailExists) {
		return accepter{}, http.StatusConflict, "an account with this email exists; sign in first, then open the invite link again"
	}
	if err != nil {
		rt.logger.Error("api: accept team invite: create user failed", slog.String("error", err.Error()), slog.String("team_id", inv.TeamID))
		return accepter{}, http.StatusInternalServerError, "internal error"
	}
	return accepter{User: u, created: true}, 0, ""
}

type teamInvitePreview struct {
	TeamName  string `json:"team_name"`
	Role      string `json:"role"`
	Email     string `json:"email"`
	ExpiresAt string `json:"expires_at"`
}

// handlePreviewTeamInvite handles GET /api/v1/team-invites/{token} for a signed
// in user deciding whether to accept.
func (rt *Router) handlePreviewTeamInvite(w http.ResponseWriter, r *http.Request) {
	db := rt.teamAdmin()
	inv, err := db.GetTeamInviteByHash(r.Context(), hashToken(r.PathValue("token")))
	if err != nil || inv.AcceptedAt != nil || inv.RevokedAt != nil || !time.Now().Before(inv.ExpiresAt) {
		writeError(w, http.StatusNotFound, store.ErrTeamInviteInvalid.Error())
		return
	}
	org, err := rt.organizations.GetOrganization(r.Context(), inv.TeamID)
	if err != nil {
		writeError(w, http.StatusNotFound, store.ErrTeamInviteInvalid.Error())
		return
	}
	writeJSON(w, http.StatusOK, teamInvitePreview{TeamName: org.Name, Role: inv.Role, Email: inv.Email, ExpiresAt: inv.ExpiresAt.UTC().Format(time.RFC3339)})
}

// landOnInviteProject points a new member's first sign in at the invited project.
func (rt *Router) landOnInviteProject(ctx context.Context, userID, projectID string) {
	db := rt.accountDB()
	if db == nil {
		return
	}
	p, err := db.GetUserPreferences(ctx, userID)
	if err == nil && p.LandingPage == "" {
		p.LandingPage = "/projects/" + projectID
		err = db.SetUserPreferences(ctx, p)
	}
	if err != nil {
		rt.logger.Warn("api: invite landing project not set", slog.String("error", err.Error()))
	}
}
