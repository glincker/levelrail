package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	loginLinkIDPrefix    = "llk_"
	loginLinkAuditPrefix = "/api/v1/auth/login-links/"
	msgLoginLinkInvalid  = "invalid or expired login link"

	errCodeLoginLinkDisabled     = "login_link_disabled"
	errCodeLoginLinkOtherAccount = "login_link_other_account"
)

// LoginLinkStore persists one-time login links.
type LoginLinkStore interface {
	CreateLoginLink(ctx context.Context, l store.LoginLink) error
	UsableLoginLink(ctx context.Context, hash string, now time.Time) (store.LoginLink, error)
	ClaimLoginLink(ctx context.Context, id string, now time.Time) error
	LoginLinkByID(ctx context.Context, id string) (store.LoginLink, error)
	RevokeLoginLink(ctx context.Context, id string, now time.Time) error
	RevokeLoginLinksForUser(ctx context.Context, userID string, now time.Time) error
	OutstandingLoginLinks(ctx context.Context, now time.Time) ([]store.LoginLink, error)
	SetLoginLinkSession(ctx context.Context, id, sessionID string) error
	IsLoginLinkSession(ctx context.Context, sessionID string) (bool, error)
}

type loginLinkContextKey struct{}

// withLoginLink marks r so the session it creates is recorded as link-made.
func withLoginLink(r *http.Request, linkID string) *http.Request {
	// ref: e85630321601
	return r.WithContext(context.WithValue(r.Context(), loginLinkContextKey{}, linkID))
}

func loginLinkFrom(ctx context.Context) string {
	id, _ := ctx.Value(loginLinkContextKey{}).(string)
	return id
}

type mintLoginLinkRequest struct {
	User       string `json:"user"`
	TTLSeconds int    `json:"ttl_seconds"`
	// MoveSession ends the caller's own browser session once the link has signed in.
	MoveSession bool `json:"move_session"`
}

type loginLinkResponse struct {
	ID        string    `json:"id"`
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
	ExpiresIn int       `json:"expires_in"`
	UserID    string    `json:"user_id"`
	Email     string    `json:"email"`
	Insecure  bool      `json:"insecure"`
}

type loginLinkSummary struct {
	ID     string `json:"id"`
	UserID string `json:"user_id"`
	Email  string `json:"email"`
	// MintedBy is an account email, or "host"; only MintedOnHost tells the two apart.
	MintedBy     string    `json:"minted_by"`
	MintedOnHost bool      `json:"minted_on_host"`
	HostUser     string    `json:"host_user,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	ExpiresAt    time.Time `json:"expires_at"`
}

type redeemLoginLinkRequest struct {
	Token         string `json:"token"`
	Preview       bool   `json:"preview"`
	SwitchAccount bool   `json:"switch_account"`
}

type loginLinkPreviewResponse struct {
	Email            string `json:"email"`
	DifferentAccount bool   `json:"different_account"`
	CurrentEmail     string `json:"current_email,omitempty"`
	// ExpiresAt and Role are sent only after the token has been validated.
	ExpiresAt time.Time `json:"expires_at"`
	Role      string    `json:"role,omitempty"`
}

const loginLinkRoleInstanceAdmin = "instance_admin"

// loginLinkRole names the account's standing for the confirmation screen; empty when unknown.
func (rt *Router) loginLinkRole(ctx context.Context, user *store.User) string {
	if hasAbility(user.Abilities, AbilityRoot) {
		return loginLinkRoleInstanceAdmin
	}
	var authStore any = rt.auth
	if w, wrapped := authStore.(interface{ Unwrap() AuthStore }); wrapped {
		authStore = w.Unwrap()
	}
	db, ok := authStore.(interface {
		UserTeamRoles(ctx context.Context, userID string) (map[string]string, error)
	})
	if !ok {
		return ""
	}
	roles, err := db.UserTeamRoles(ctx, user.ID)
	if err != nil {
		rt.logger.Warn("api: login link: read team roles failed", slog.String("user_id", user.ID), slog.String("error", err.Error()))
		return ""
	}
	best := ""
	for _, role := range roles {
		if best == "" || store.TeamRoleAtLeast(role, best) {
			best = role
		}
	}
	return best
}

func (rt *Router) loginLinksEnabled(ctx context.Context) bool {
	return rt.loginLinks != nil && rt.runtimeSettings.Bool(ctx, runtimesettings.KeyAuthLoginLinkEnabled)
}

// loginLinkAdmin returns the account behind the caller, writing the refusal
// itself unless the caller is an unrestricted instance admin.
func (rt *Router) loginLinkAdmin(w http.ResponseWriter, r *http.Request) (*store.User, signInActor, bool) {
	ctx := r.Context()
	deny := func(msg string) (*store.User, signInActor, bool) {
		writeError(w, http.StatusForbidden, msg)
		return nil, signInActor{}, false
	}
	fail := func(err error) (*store.User, signInActor, bool) {
		rt.internalError(w, "api: login link: authorize caller failed", err)
		return nil, signInActor{}, false
	}
	var userID, principalType, principalID string
	var actor signInActor
	if _, pinned := rt.currentPinnedSession(r); pinned {
		return deny("login links cannot be managed from a link or token session")
	}
	if id, ok := rt.currentSessionUserID(r); ok {
		userID, principalType, principalID = id, store.PrincipalTypeUser, id
		actor = signInActor{kind: store.PrincipalTypeUser, id: id}
	} else {
		raw, ok := bearerToken(r)
		if !ok {
			return deny("an instance admin is required")
		}
		rec, err := rt.lookupBearerToken(ctx, raw)
		if err != nil {
			return fail(err)
		}
		if rec.AgentName != "" || rec.AgentID != "" || rec.Name == AIAssistantTokenName {
			return deny("agent tokens cannot manage login links")
		}
		if rec.OwnerUserID == "" {
			return deny("this token belongs to no account; use an account token")
		}
		if _, usable, _ := rt.pinnedOrigin(ctx, rec.ID); !usable {
			return deny("this token cannot manage login links (limited to networks, rotated or ended)")
		}
		userID, principalType, principalID = rec.OwnerUserID, store.PrincipalTypeToken, rec.ID
		actor = signInActor{kind: store.PrincipalTypeToken, id: rec.ID, name: rec.Name}
	}
	scope, err := rt.principalTeamScope(ctx, principalType, principalID)
	if err != nil {
		return fail(err)
	}
	roots, err := rt.rootIDs(ctx)
	if err != nil {
		return fail(err)
	}
	if _, root := roots[userID]; !root || scope != nil {
		return deny("an instance admin is required")
	}
	user, err := rt.auth.GetUserByID(ctx, userID)
	if err != nil {
		return fail(err)
	}
	if actor.name == "" {
		actor.name = user.Email
	}
	return user, actor, true
}

// fromLoginLinkSession reports whether the cookie session was itself made by a login link.
func (rt *Router) fromLoginLinkSession(r *http.Request) (bool, error) {
	sid, ok := rt.cookieSessionID(r)
	if !ok {
		return false, nil
	}
	return rt.loginLinks.IsLoginLinkSession(r.Context(), sid)
}

func (rt *Router) cookieSessionID(r *http.Request) (string, bool) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return "", false
	}
	return rt.libSessions.SessionIDFor(r.Context(), c.Value)
}

// endMintingSession finishes a move: the link's new session is live, so the one that made it ends.
func (rt *Router) endMintingSession(r *http.Request, user store.User, linkID string) {
	ctx := context.WithoutCancel(r.Context())
	link, err := rt.loginLinks.LoginLinkByID(ctx, linkID)
	if err != nil {
		rt.logger.Error("api: login link: read minting session failed", slog.String("link_id", linkID), slog.String("error", err.Error()))
		return
	}
	if link.MintSessionID == "" {
		return
	}
	revoked, err := rt.libSessions.RevokeUserSession(ctx, user.ID, link.MintSessionID)
	if err != nil {
		rt.logger.Error("api: login link: end minting session failed", slog.String("link_id", linkID), slog.String("error", err.Error()))
		return
	}
	if revoked {
		actor := signInActor{kind: store.PrincipalTypeUser, id: user.ID, name: user.Email}
		rt.auditSignIn(ctx, r, actor, store.AuditActionSessionRevoke, securitySessionsAuditPath+link.MintSessionID, http.StatusNoContent)
		rt.sec.posture.invalidate()
	}
}

func (rt *Router) findLoginLinkTarget(ctx context.Context, ref string) (*store.User, error) {
	users, err := rt.auth.ListUsers(ctx)
	if err != nil {
		return nil, fmt.Errorf("api: list users: %w", err)
	}
	for i := range users {
		if users[i].ID == ref || strings.EqualFold(users[i].Email, ref) {
			return &users[i], nil
		}
	}
	return nil, store.ErrUserNotFound
}

// loginLinkURL puts the token in the fragment, which never reaches a server or proxy log.
func (rt *Router) loginLinkURL(r *http.Request, token string) string {
	return strings.Replace(rt.sessionLinkURL(r, token), "?session_link=", "#link=", 1)
}

func insecureLinkURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" {
		return false
	}
	return !isLoopbackName(u.Hostname())
}

// handleMintLoginLink creates a one-time dashboard login link; instance admins only.
func (rt *Router) handleMintLoginLink(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !rt.loginLinksEnabled(ctx) {
		writeCodedError(w, http.StatusForbidden, errCodeLoginLinkDisabled, "one-time login links are turned off")
		return
	}
	caller, actor, ok := rt.loginLinkAdmin(w, r)
	if !ok {
		return
	}
	linked, err := rt.fromLoginLinkSession(r)
	if err != nil {
		rt.internalError(w, "api: login link: check session failed", err)
		return
	}
	if linked {
		writeError(w, http.StatusForbidden, "a session started from a login link cannot make another one")
		return
	}
	var req mintLoginLinkRequest
	if r.ContentLength != 0 {
		var ok bool
		if req, ok = decodeJSON[mintLoginLinkRequest](w, r, 4096, decodeMessage(msgInvalidBody)); !ok {
			return
		}
	}
	if req.TTLSeconds < 0 {
		writeError(w, http.StatusBadRequest, "ttl_seconds must be positive")
		return
	}
	target := caller
	if ref := strings.TrimSpace(req.User); ref != "" {
		target, err = rt.findLoginLinkTarget(ctx, ref)
		if errors.Is(err, store.ErrUserNotFound) {
			writeError(w, http.StatusNotFound, "no such user")
			return
		}
		if err != nil {
			rt.internalError(w, "api: login link: find user failed", err)
			return
		}
	}
	if rt.ssoBlocksLocalSignIn(ctx, target.ID) {
		writeError(w, http.StatusForbidden, "this account is disabled or must sign in with single sign-on")
		return
	}
	roots, err := rt.rootIDs(ctx)
	if err != nil {
		rt.internalError(w, "api: login link: load instance admins failed", err)
		return
	}
	if _, root := roots[target.ID]; root && target.ID != caller.ID {
		writeError(w, http.StatusForbidden, "a login link cannot sign in to another instance admin")
		return
	}
	mustChange, err := rt.mustChangePassword(ctx, target.ID)
	if err != nil {
		rt.internalError(w, "api: login link: read account state failed", err, slog.String("user_id", target.ID))
		return
	}
	if mustChange {
		writeError(w, http.StatusForbidden, passwordChangeRequiredMessage)
		return
	}
	mintSession := ""
	if req.MoveSession {
		var ok bool
		if mintSession, ok = rt.cookieSessionID(r); !ok || target.ID != caller.ID {
			writeError(w, http.StatusBadRequest, "move_session needs your own browser session and your own account")
			return
		}
	}
	ttl := rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAuthLoginLinkTTLSeconds)
	if req.TTLSeconds > 0 && req.TTLSeconds < ttl {
		ttl = req.TTLSeconds
	}
	plaintext, err := randomToken()
	if err != nil {
		rt.internalError(w, "api: login link: generate token failed", err)
		return
	}
	id, err := randomOpaqueID(loginLinkIDPrefix)
	if err != nil {
		rt.internalError(w, "api: login link: generate id failed", err)
		return
	}
	now := time.Now().UTC()
	link := store.LoginLink{
		ID: id, TokenHash: hashToken(plaintext), UserID: target.ID, MintedBy: caller.ID,
		CreatedAt: now, ExpiresAt: now.Add(time.Duration(ttl) * time.Second), MintSessionID: mintSession,
	}
	if err := rt.loginLinks.CreateLoginLink(ctx, link); err != nil {
		rt.internalError(w, "api: login link: save failed", err)
		return
	}
	rt.auditSignIn(ctx, r, actor, store.AuditActionLoginLinkMint, loginLinkAuditPrefix+id, http.StatusCreated)
	linkURL := rt.loginLinkURL(r, plaintext)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, loginLinkResponse{
		ID: id, URL: linkURL, ExpiresAt: link.ExpiresAt, ExpiresIn: ttl,
		UserID: target.ID, Email: target.Email, Insecure: insecureLinkURL(linkURL),
	})
}

// handleListLoginLinks lists outstanding one-time login links; tokens are never returned.
func (rt *Router) handleListLoginLinks(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := rt.loginLinkAdmin(w, r); !ok {
		return
	}
	out := []loginLinkSummary{}
	if rt.loginLinks == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	links, err := rt.loginLinks.OutstandingLoginLinks(r.Context(), time.Now())
	if err != nil {
		rt.internalError(w, "api: login link: list failed", err)
		return
	}
	users, err := rt.auth.ListUsers(r.Context())
	if err != nil {
		rt.internalError(w, "api: login link: list users failed", err)
		return
	}
	emails := make(map[string]string, len(users))
	for _, u := range users {
		emails[u.ID] = u.Email
	}
	for _, l := range links {
		minter := emails[l.MintedBy]
		if l.MintedOnHost {
			minter = HostLoginLinkActor
		}
		out = append(out, loginLinkSummary{
			ID: l.ID, UserID: l.UserID, Email: emails[l.UserID], MintedBy: minter, MintedOnHost: l.MintedOnHost, HostUser: l.HostOSUser,
			CreatedAt: l.CreatedAt, ExpiresAt: l.ExpiresAt,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleRevokeLoginLink revokes an unused one-time login link.
func (rt *Router) handleRevokeLoginLink(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_, actor, ok := rt.loginLinkAdmin(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if rt.loginLinks == nil {
		writeError(w, http.StatusNotFound, "no outstanding login link with that id")
		return
	}
	err := rt.loginLinks.RevokeLoginLink(ctx, id, time.Now())
	if errors.Is(err, store.ErrLoginLinkUnusable) {
		writeError(w, http.StatusNotFound, "no outstanding login link with that id")
		return
	}
	if err != nil {
		rt.internalError(w, "api: login link: revoke failed", err, slog.String("link_id", id))
		return
	}
	rt.auditSignIn(ctx, r, actor, store.AuditActionLoginLinkRevoke, loginLinkAuditPrefix+id, http.StatusNoContent)
	w.WriteHeader(http.StatusNoContent)
}

// revokeLoginLinks drops outstanding links for userID, or every link when userID is empty.
func (rt *Router) revokeLoginLinks(ctx context.Context, userID string) {
	if rt.loginLinks == nil {
		return
	}
	rt.mfaPending.revokeUser(userID)
	if err := rt.loginLinks.RevokeLoginLinksForUser(ctx, userID, time.Now()); err != nil {
		rt.logger.Warn("api: revoke login links failed", slog.String("user_id", userID), slog.String("error", err.Error()))
	}
}

func (rt *Router) mustChangePassword(ctx context.Context, userID string) (bool, error) {
	if rt.authEngine == nil {
		return false, nil
	}
	states, err := rt.authEngine.AccountStates(ctx)
	if err != nil {
		return false, fmt.Errorf("api: read account states: %w", err)
	}
	return states[userID].MustChangePassword, nil
}

// loginLinkPeople rechecks that both the target and the minter may still use link.
func (rt *Router) loginLinkPeople(ctx context.Context, link store.LoginLink) (*store.User, error) {
	user, err := rt.auth.GetUserByID(ctx, link.UserID)
	if errors.Is(err, store.ErrUserNotFound) {
		return nil, store.ErrLoginLinkUnusable
	}
	if err != nil {
		return nil, fmt.Errorf("api: load link user: %w", err)
	}
	roots, err := rt.rootIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("api: load instance admins: %w", err)
	}
	mustChange, err := rt.mustChangePassword(ctx, link.UserID)
	if err != nil {
		return nil, err
	}
	_, minterRoot := roots[link.MintedBy]
	_, targetRoot := roots[link.UserID]
	if !minterRoot || (targetRoot && link.UserID != link.MintedBy) || mustChange ||
		rt.ssoBlocksLocalSignIn(ctx, link.UserID) || rt.accountDisabled(ctx, link.MintedBy) {
		return nil, store.ErrLoginLinkUnusable
	}
	return user, nil
}

// usableLoginLink loads the unconsumed link behind token.
func (rt *Router) usableLoginLink(ctx context.Context, token string) (store.LoginLink, *store.User, error) {
	link, err := rt.loginLinks.UsableLoginLink(ctx, hashToken(token), time.Now())
	if err != nil {
		return store.LoginLink{}, nil, err
	}
	user, err := rt.loginLinkPeople(ctx, link)
	return link, user, err
}

// recheckLoginLink reruns the link checks when the second factor arrives.
func (rt *Router) recheckLoginLink(ctx context.Context, linkID string) (store.LoginLink, error) {
	if !rt.loginLinksEnabled(ctx) {
		return store.LoginLink{ID: linkID}, store.ErrLoginLinkUnusable
	}
	link, err := rt.loginLinks.LoginLinkByID(ctx, linkID)
	if err != nil {
		return store.LoginLink{ID: linkID}, err
	}
	if link.RevokedAt != nil {
		return link, store.ErrLoginLinkUnusable
	}
	_, err = rt.loginLinkPeople(ctx, link)
	return link, err
}

func (rt *Router) refuseLoginLink(ctx context.Context, w http.ResponseWriter, r *http.Request, link store.LoginLink, err error) {
	if !errors.Is(err, store.ErrLoginLinkUnusable) {
		rt.internalError(w, "api: login link: redeem failed", err)
		return
	}
	id := link.ID
	if id == "" {
		id = "unknown"
	}
	rt.auditSignIn(ctx, r, anonymousSignIn(link.UserID), store.AuditActionLoginLinkFail, loginLinkAuditPrefix+id, http.StatusUnauthorized)
	writeError(w, http.StatusUnauthorized, msgLoginLinkInvalid)
}

// loginLinkHostDetail names a host creator on the use row; empty for account-made links.
func loginLinkHostDetail(link store.LoginLink) string {
	if !link.MintedOnHost {
		return ""
	}
	detail, err := json.Marshal(map[string]string{"minted_by": hostMinterName(link.HostOSUser)})
	if err != nil {
		return ""
	}
	return string(detail)
}

// handleRedeemLoginLink signs in with a one-time login link. With preview set it
// only names the account, so a click is needed to consume it.
func (rt *Router) handleRedeemLoginLink(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	if !rt.allowTokenRedeem(w, r, "login-link-redeem") || refuseUnsafeSignInPOST(w, r) || rt.refuseInsecureLogin(w, r) {
		return
	}
	req, ok := decodeJSON[redeemLoginLinkRequest](w, r, 4096, decodeMessage(msgInvalidBody))
	if !ok {
		return
	}
	if req.Token == "" {
		writeError(w, http.StatusBadRequest, msgInvalidBody)
		return
	}
	if !rt.loginLinksEnabled(ctx) {
		rt.refuseLoginLink(ctx, w, r, store.LoginLink{}, store.ErrLoginLinkUnusable)
		return
	}
	link, user, err := rt.usableLoginLink(ctx, req.Token)
	if err != nil {
		rt.refuseLoginLink(ctx, w, r, link, err)
		return
	}
	current, signedIn, err := rt.cookieAccount(r)
	if err != nil {
		rt.sessionUnknown(w, err)
		return
	}
	different := signedIn && current.key != user.ID
	if req.Preview {
		writeJSON(w, http.StatusOK, loginLinkPreviewResponse{
			Email: user.Email, DifferentAccount: different, CurrentEmail: current.label,
			ExpiresAt: link.ExpiresAt, Role: rt.loginLinkRole(ctx, user),
		})
		return
	}
	if different && !req.SwitchAccount {
		writeCodedError(w, http.StatusConflict, errCodeLoginLinkOtherAccount, "this browser is signed in to a different account")
		return
	}
	totpOn, err := rt.totpEnabled(ctx, user.ID)
	if err != nil {
		rt.internalError(w, "api: login link: read two-factor status failed", err, slog.String("user_id", user.ID))
		return
	}
	if err := rt.loginLinks.ClaimLoginLink(ctx, link.ID, time.Now()); err != nil {
		rt.refuseLoginLink(ctx, w, r, link, err)
		return
	}
	rt.auditSignInDetail(ctx, r, anonymousSignIn(user.ID), store.AuditActionLoginLinkRedeem, loginLinkAuditPrefix+link.ID, http.StatusOK, loginLinkHostDetail(link))
	if signedIn && different {
		rt.sessions.revoke(current.cookie)
	}
	// A link replaces the password only: an enrolled second factor is still asked.
	if totpOn {
		pending, perr := rt.mfaPending.createForLink(user.ID, link.ID)
		if perr != nil {
			rt.internalError(w, "api: login link: create mfa pending token failed", perr, slog.String("user_id", user.ID))
			return
		}
		writeJSON(w, http.StatusOK, loginResponse{MFARequired: true, MFAToken: pending})
		return
	}
	if err := rt.establishSession(w, withLoginLink(r, link.ID), *user); err != nil {
		rt.internalError(w, "api: login link: establish session failed", err, slog.String("user_id", user.ID))
		return
	}
	writeJSON(w, http.StatusOK, loginResponse{Email: user.Email, DisplayName: user.DisplayName})
}
