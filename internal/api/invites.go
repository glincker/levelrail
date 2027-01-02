package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/email"
	"github.com/glincker/levelrail/internal/identity"
	"github.com/glincker/levelrail/internal/mailtemplates"
	"github.com/glincker/levelrail/internal/store"
)

// defaultInviteTTL is the fallback when the control plane isn't given an
// explicit one (Router.inviteTTL, set via WithInviteTTL): long enough for
// an invited teammate to actually see the email, short enough that a
// forgotten, unopened invite doesn't stay valid indefinitely.
const defaultInviteTTL = 7 * 24 * time.Hour

// inviteSendTimeout bounds handleCreateInvite's background send, the
// same reasoning as passwordResetSendTimeout (password_reset.go).
const inviteSendTimeout = 30 * time.Second

func randomInviteID() (string, error) {
	return randomOpaqueID("inv_")
}

// effectiveInviteTTL returns rt.inviteTTL, falling back to
// defaultInviteTTL when unset, the same "0 means use the default" shape
// sessionTTL/previewTTL already use.
func (rt *Router) effectiveInviteTTL() time.Duration {
	if rt.inviteTTL > 0 {
		return rt.inviteTTL
	}
	return defaultInviteTTL
}

// inviteResource is the wire shape for an invite in list/create
// responses. Expired is computed at read time from ExpiresAt rather than
// stored, so it's always accurate even for an invite that's sat in the
// list past its expiry without anyone revoking it.
type inviteResource struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role,omitempty"`
	Abilities []string  `json:"abilities"`
	CreatedBy string    `json:"created_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Expired   bool      `json:"expired"`
}

func toInviteResource(inv store.Invite) inviteResource {
	return inviteResource{
		ID:        inv.ID,
		Email:     inv.Email,
		Role:      inv.Role,
		Abilities: inv.Abilities,
		CreatedBy: inv.CreatedBy,
		CreatedAt: inv.CreatedAt,
		ExpiresAt: inv.ExpiresAt,
		Expired:   time.Now().After(inv.ExpiresAt),
	}
}

type createInviteRequest struct {
	Email string `json:"email"`
	// Role, when non-empty, names a curated preset (roles.go) applied
	// instead of Abilities, same precedence as createUserRequest.Role.
	Role      string   `json:"role,omitempty"`
	Abilities []string `json:"abilities,omitempty"`
	// RoleID names a stored role and wins over Role and Abilities.
	RoleID string `json:"role_id,omitempty"`
}

// createInviteResponse is handleCreateInvite's own response shape: the
// invite plus Link, the accept URL carrying the plaintext token. Unlike
// a token's plaintext (CreateTokenDialog's "shown once" secret), Link is
// meant to be re-shareable by the admin (Slack, email forward), so it's
// not a one-time reveal, just never persisted anywhere itself, only its
// hash is (store.Invite.TokenHash).
type createInviteResponse struct {
	inviteResource
	Link string `json:"link"`
	// EmailQueued is false when no email is set up, so the link must be sent by hand.
	EmailQueued bool `json:"email_queued"`
}

// handleCreateInvite handles POST /api/v1/invites: mints an invite token
// for one specific, named email and best-effort emails a link to it.
// AbilityWrite-gated (routes.go), not AbilityRoot: the caller picks the
// invited abilities (directly, or via a role resolved through
// resolveAbilities), so this enforces a privilege cap below, refusing to
// grant an ability the caller doesn't themselves hold. That cap is the
// actual security boundary, not the route's own ability gate. The
// response always carries Link itself, regardless of whether email
// delivery is configured or succeeds: email is best-effort, not
// required, so a control plane with no SMTP configured must stay
// fully usable via copy/paste, not degrade into a dead end.
func (rt *Router) handleCreateInvite(w http.ResponseWriter, r *http.Request) {
	// An accepted invite is a full account, so a token or pinned session could otherwise mint itself one.
	if !rt.signedInUserSession(r) {
		writeError(w, http.StatusForbidden, "invites can only be created from a signed-in user session")
		return
	}
	var req createInviteRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.Email == "" {
		writeError(w, http.StatusBadRequest, "email is required")
		return
	}
	if err := email.ValidateAddress(req.Email); err != nil {
		writeError(w, http.StatusBadRequest, "email must be a single valid email address")
		return
	}
	if req.RoleID != "" && !requireAccessRolesFeature(w) {
		return
	}
	abilities, role, err := rt.resolveStoredAbilities(r.Context(), req.RoleID, req.Role, req.Abilities)
	if err != nil {
		rt.writeResolveError(w, "create invite", err)
		return
	}
	if role != nil {
		req.Role = role.Name
	}

	callerAbilities, err := rt.callerAbilities(r)
	if err != nil {
		rt.internalError(w, "api: create invite: resolve caller abilities failed", err)
		return
	}
	for _, a := range abilities {
		if !hasAbility(callerAbilities, a) {
			writeError(w, http.StatusForbidden, fmt.Sprintf("cannot invite a user with abilities you don't hold yourself: %s", a))
			return
		}
	}

	taken, err := rt.emailHasAccount(r.Context(), req.Email)
	if err != nil {
		rt.internalError(w, "api: create invite: look up user failed", err)
		return
	}
	if taken {
		writeError(w, http.StatusConflict, inviteAccountExistsMessage)
		return
	}

	plaintext, err := randomToken()
	if err != nil {
		rt.internalError(w, "api: create invite: generate token failed", err)
		return
	}
	id, err := randomInviteID()
	if err != nil {
		rt.internalError(w, "api: create invite: generate id failed", err)
		return
	}

	callerID, _ := rt.currentSessionUserID(r)
	now := time.Now().UTC()
	inv := store.Invite{
		ID:        id,
		Email:     req.Email,
		Role:      req.Role,
		Abilities: abilities,
		TokenHash: hashToken(plaintext),
		CreatedBy: callerID,
		CreatedAt: now,
		ExpiresAt: now.Add(rt.effectiveInviteTTL()),
	}
	if err := rt.saveInvite(r.Context(), inv); errors.Is(err, store.ErrInviteEmailExists) {
		writeError(w, http.StatusConflict, "a pending invite already exists for this email")
		return
	} else if err != nil {
		rt.internalError(w, "api: create invite: save failed", err)
		return
	}

	link := rt.inviteURL(r.Context(), plaintext)
	go rt.sendInviteEmail(context.Background(), inv.Email, link) //nolint:gosec // deliberately outlives the request: the response is already written before this runs, same as sendPasswordResetEmail's own background send

	writeJSON(w, http.StatusCreated, createInviteResponse{inviteResource: toInviteResource(inv), Link: linkForCaller(r, link), EmailQueued: rt.emailReady(r.Context())})
}

// saveInvite stores inv, first closing a pending one for the same email that can no longer be accepted.
func (rt *Router) saveInvite(ctx context.Context, inv store.Invite) error {
	err := rt.invites.SaveInvite(ctx, inv)
	if !errors.Is(err, store.ErrInviteEmailExists) {
		return err
	}
	pending, lerr := rt.invites.ListPendingInvites(ctx)
	if lerr != nil {
		return fmt.Errorf("list pending invites: %w", lerr)
	}
	for _, old := range pending {
		if old.Email != inv.Email {
			continue
		}
		ok, cerr := rt.issuerStillHolds(ctx, old.CreatedBy, old.Abilities)
		if cerr != nil {
			return cerr
		}
		if !ok {
			if rerr := rt.invites.RevokeInvite(ctx, old.ID); rerr != nil {
				return fmt.Errorf("close unusable invite: %w", rerr)
			}
			return rt.invites.SaveInvite(ctx, inv)
		}
	}
	return err
}

// sendInviteEmail is handleCreateInvite's background half: every early
// return here is expected and silent to the caller, the response was
// already written with the link before this runs, matching
// sendPasswordResetEmail's own shape.
func (rt *Router) sendInviteEmail(ctx context.Context, email, link string) {
	ctx, cancel := context.WithTimeout(ctx, inviteSendTimeout)
	defer cancel()

	if rt.emailSender == nil {
		rt.logger.Warn("api: create invite: no email capability configured on this control plane")
		return
	}
	vals := map[string]string{"invite_link": link, "expires_in": fmt.Sprintf("%d days", int(rt.effectiveInviteTTL().Hours()/24))}
	if err := rt.sendMailEvent(ctx, mailtemplates.EventUserInvite, email, vals); err != nil {
		rt.logger.Error("api: create invite: send email failed", slog.String("error", err.Error()))
	}
}

// inviteURL builds the link an invite's email points at and its create
// response returns. The token rides in the fragment so no log or Referer sees it; the same "absolute against the primary domain when
// set, bare path otherwise" shape passwordResetURL uses.
func (rt *Router) inviteURL(ctx context.Context, token string) string {
	return rt.emailLinkBase(ctx) + "/accept-invite#token=" + token
}

// emailLinkBase is the absolute origin an emailed link must start with: the
// primary domain when set, else the configured dashboard URL, else "" (a
// bare path, which only works if the reader pastes it onto the dashboard
// origin). The request Host is deliberately never used: a caller could forge
// it to point an invitee at a lookalike site.
func (rt *Router) emailLinkBase(ctx context.Context) string {
	settings, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err == nil && settings.PrimaryDomain != "" {
		return rt.publicHTTPSURL(ctx, settings.PrimaryDomain)
	}
	if u, derr := rt.ingressSettings.GetDashboardURL(ctx); derr == nil {
		return u
	}
	return ""
}

// linkForCaller makes a bare path absolute for the signed-in creator, from the address they reached us on.
// Never use it for mailed links: the mail's reader did not choose that request.
func linkForCaller(r *http.Request, link string) string {
	if !strings.HasPrefix(link, "/") {
		return link
	}
	base := deviceVerificationBase(r)
	if base != configuredDashboardURL() {
		u, err := url.Parse(base)
		if err != nil || u.User != nil || !validHostPort(u.Host) || base != u.Scheme+"://"+u.Host {
			return link
		}
	}
	return base + link
}

// handleListInvites handles GET /api/v1/invites: every invite not yet
// accepted or revoked, for the Users settings page's pending-invites
// list. AbilityRead, the same tier GET /api/v1/users uses: this is who
// has been invited, not a credential (the plaintext token itself is
// never returned here, only ever in the create response above). A root
// caller sees every pending invite; anyone else sees only the ones they
// created themselves, consistent with handleRevokeInvite's own
// creator-or-root rule below: a non-root caller seeing an invite they
// can't act on is confusing, not useful.
func (rt *Router) handleListInvites(w http.ResponseWriter, r *http.Request) {
	invites, err := rt.invites.ListPendingInvites(r.Context())
	if err != nil {
		rt.internalError(w, "api: list invites failed", err)
		return
	}
	callerAbilities, err := rt.callerAbilities(r)
	if err != nil {
		rt.internalError(w, "api: list invites: resolve caller abilities failed", err)
		return
	}
	callerID, _ := rt.currentSessionUserID(r)
	isRoot := hasAbility(callerAbilities, AbilityRoot)

	out := make([]inviteResource, 0, len(invites))
	for _, inv := range invites {
		if !isRoot && inv.CreatedBy != callerID {
			continue
		}
		out = append(out, toInviteResource(inv))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleRevokeInvite handles DELETE /api/v1/invites/{id}: AbilityWrite,
// same tier as handleCreateInvite, plus a caller-scoped check here: only
// a root caller or the invite's own creator may revoke it. Revoking an
// already-accepted invite is a 400, not a 404: the caller almost
// certainly meant "stop this from being usable," and an already-accepted
// invite already can't be, so the clearest response is saying why, not
// pretending the row never existed.
func (rt *Router) handleRevokeInvite(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	inv, err := rt.invites.GetInviteByID(r.Context(), id)
	if errors.Is(err, store.ErrInviteNotFound) {
		writeError(w, http.StatusNotFound, "invite not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: revoke invite: load invite failed", err, slog.String("invite_id", id))
		return
	}

	callerAbilities, err := rt.callerAbilities(r)
	if err != nil {
		rt.internalError(w, "api: revoke invite: resolve caller abilities failed", err)
		return
	}
	callerID, _ := rt.currentSessionUserID(r)
	if !hasAbility(callerAbilities, AbilityRoot) && inv.CreatedBy != callerID {
		writeError(w, http.StatusForbidden, "you can only revoke invites you created")
		return
	}

	err = rt.invites.RevokeInvite(r.Context(), id)
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, store.ErrInviteNotFound):
		writeError(w, http.StatusNotFound, "invite not found")
	case errors.Is(err, store.ErrInviteAlreadyAccepted):
		writeError(w, http.StatusBadRequest, "invite already accepted")
	case errors.Is(err, store.ErrInviteAlreadyRevoked):
		writeError(w, http.StatusBadRequest, "invite already revoked")
	default:
		rt.internalError(w, "api: revoke invite failed", err, slog.String("invite_id", id))
	}
}

type previewInviteRequest struct {
	Token string `json:"token"`
}

// invitePreviewResponse is all a link holder learns before choosing a password.
type invitePreviewResponse struct {
	Email     string    `json:"email"`
	Role      string    `json:"role,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
}

// handlePreviewInvite shows who a pending invite is for and when it expires.
// Public and read only; the token travels in the body so no access log records it.
func (rt *Router) handlePreviewInvite(w http.ResponseWriter, r *http.Request) {
	if !rt.allowTokenRedeem(w, r, "invite-accept") {
		return
	}
	if rt.refuseInsecureLogin(w, r) {
		return
	}
	var req previewInviteRequest
	if !decodeReq(w, r, &req) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	inv, err := rt.usableInvite(r.Context(), req.Token)
	if errors.Is(err, errInvalidOrExpiredInvite) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		rt.internalError(w, "api: preview invite: load invite failed", err)
		return
	}
	writeJSON(w, http.StatusOK, invitePreviewResponse{Email: inv.Email, Role: inv.Role, ExpiresAt: inv.ExpiresAt})
}

// usableInvite resolves a token to a pending invite; every dead state is the same error.
func (rt *Router) usableInvite(ctx context.Context, token string) (*store.Invite, error) {
	if token == "" {
		return nil, errInvalidOrExpiredInvite
	}
	inv, err := rt.invites.GetInviteByHash(ctx, hashToken(token))
	if errors.Is(err, store.ErrInviteNotFound) {
		return nil, errInvalidOrExpiredInvite
	}
	if err != nil {
		return nil, err
	}
	if inv.AcceptedAt != nil || inv.RevokedAt != nil || time.Now().After(inv.ExpiresAt) {
		return nil, errInvalidOrExpiredInvite
	}
	if ok, err := rt.issuerStillHolds(ctx, inv.CreatedBy, inv.Abilities); err != nil {
		return nil, err
	} else if !ok {
		return nil, errInvalidOrExpiredInvite
	}
	return inv, nil
}

// issuerStillHolds applies the create-time ability cap again, as the inviter's access can change
// while the link is pending. An invite with no recorded issuer is refused.
func (rt *Router) issuerStillHolds(ctx context.Context, issuerID string, abilities []string) (bool, error) {
	if issuerID == "" {
		return false, nil
	}
	u, err := rt.auth.GetUserByID(ctx, issuerID)
	if errors.Is(err, store.ErrUserNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load invite issuer: %w", err)
	}
	disabled, err := rt.readAccountDisabled(ctx, issuerID)
	if err != nil {
		return false, fmt.Errorf("read issuer state: %w", err)
	}
	return !disabled && !slices.ContainsFunc(abilities, func(a string) bool { return !hasAbility(u.Abilities, a) }), nil
}

type acceptInviteRequest struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}

// errInvalidOrExpiredInvite covers every way a token can fail (not
// found, expired, already accepted, revoked): distinguishing them isn't
// worth the complexity, matching errInvalidOrExpiredResetToken's own
// reasoning in password_reset.go.
var errInvalidOrExpiredInvite = errors.New("invalid or expired invite")

// handleAcceptInvite handles POST /api/v1/invites/accept: necessarily
// unauthenticated, gated by possession of the invite token itself,
// exactly like handleResetPassword. Unlike that flow there is no
// existing account to update: this creates exactly the one user the
// invite named, through createLocalUser (users.go), the same insertion
// POST /api/v1/auth/users uses, so an invited account is never anything
// other than a normal user with the abilities the invite carried. Never
// open-ended: a token only ever accepts as the email it was minted for,
// with the abilities that were fixed at creation, not whatever the
// caller sends.
func (rt *Router) handleAcceptInvite(w http.ResponseWriter, r *http.Request) {
	if !rt.allowTokenRedeem(w, r, "invite-accept") {
		return
	}
	if rt.refuseInsecureLogin(w, r) {
		return
	}
	var req acceptInviteRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.Token == "" {
		writeError(w, http.StatusBadRequest, "token is required")
		return
	}
	if msg := rt.passwordProblem(r.Context(), "password", req.Password); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	inv, err := rt.usableInvite(r.Context(), req.Token)
	if errors.Is(err, errInvalidOrExpiredInvite) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		rt.internalError(w, "api: accept invite: load invite failed", err)
		return
	}

	// Checked before the claim so a refusal does not spend the link.
	if msg := rt.passwordProblem(r.Context(), "password", req.Password, inv.Email); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	taken, err := rt.emailHasAccount(r.Context(), inv.Email)
	if err != nil {
		rt.internalError(w, "api: accept invite: look up user failed", err)
		return
	}
	if taken {
		writeError(w, http.StatusConflict, inviteAccountExistsMessage)
		return
	}

	// Claimed before the user is created, the same "single atomic race
	// point" reasoning ClaimPasswordResetToken's own doc comment gives:
	// at most one of two concurrent accepts can win this update, so at
	// most one user ever gets created from one invite.
	if err := rt.invites.ClaimInvite(r.Context(), inv.ID); err != nil {
		writeError(w, http.StatusBadRequest, errInvalidOrExpiredInvite.Error())
		return
	}

	user, err := rt.createLocalUser(r.Context(), inv.Email, "", req.Password, inv.Abilities)
	if errors.Is(err, store.ErrUserEmailExists) {
		writeError(w, http.StatusConflict, inviteAccountExistsMessage)
		return
	} else if err != nil {
		rt.internalError(w, "api: accept invite: create user failed", err)
		return
	}

	rt.assignInviteRole(r.Context(), user.ID, inv)

	// Audited before the session step so a session failure cannot leave a created account without a row.
	rt.recordAuthAudit(r, user.ID, accountEventInviteAccepted, http.StatusCreated, map[string]string{"invite_id": inv.ID})

	if err := rt.establishSession(w, r, user); err != nil {
		rt.internalError(w, "api: accept invite: establish session failed", err)
		return
	}
	writeJSON(w, http.StatusCreated, loginResponse{Email: user.Email, DisplayName: user.DisplayName})
}

const inviteAccountExistsMessage = "a user with this email already exists"

// emailHasAccount reports whether email already belongs to a user. A failed lookup is an error, never "no".
func (rt *Router) emailHasAccount(ctx context.Context, email string) (bool, error) {
	_, err := rt.auth.GetUserByEmail(ctx, identity.NormalizeEmail(email))
	if errors.Is(err, store.ErrUserNotFound) {
		return false, nil
	}
	return err == nil, err
}

// assignInviteRole links the new user to the invite's stored role, only while the role still grants exactly what the invite promised.
func (rt *Router) assignInviteRole(ctx context.Context, userID string, inv *store.Invite) {
	if inv.Role == "" {
		return
	}
	role, ok, err := rt.resolveRoleSelection(ctx, "", inv.Role)
	if err != nil || !ok || !abilitySetsEqual(role.Abilities, inv.Abilities) {
		return
	}
	if err := rt.roles.SetUserRole(ctx, userID, role.ID); err != nil {
		rt.logger.Warn("api: accept invite: assign role failed", slog.String("user_id", userID), slog.String("error", err.Error()))
	}
}
