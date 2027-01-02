package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tokenhash"
)

// sessionCookieName is deliberately generic, not a brand-derived string:
// the project's naming rule bans product-name strings in source, and a
// cookie name doesn't need branding to do its job.
const sessionCookieName = "session_token"

// defaultSessionTTL is the fallback when the control plane isn't given
// an explicit one (Router.sessionTTL, set via WithSessionTTL). The
// project's "no hardcoded thresholds, use env vars" rule is honored at
// cmd/levelrail/main.go, which reads APP_SESSION_TTL and passes it down;
// this constant is only the value used when that env var is unset, the
// same "relative default, env override" shape openStore's data
// directory and loadBrand's file path already use.
const defaultSessionTTL = 24 * time.Hour

// session is one logged-in session, identified by the real user it
// belongs to. Multiple distinct users can each hold any number of live
// sessions; every session grants the same access (see requireAbility).
//
// principalType, pinnedAbilities and pinnedDisplayName exist only for a
// session minted from an API token via a session link (createPinned):
// an API token has no users row to attach a session to, so its
// abilities/display name are snapshotted at mint time instead of
// resolved live the way a normal user session's are. Left zero-valued
// (principalType == "") for every ordinary login session, which keeps
// create/lookup/get's existing behavior unchanged.
type session struct {
	userID            string
	expiresAt         time.Time
	principalType     string
	pinnedAbilities   []string
	pinnedDisplayName string
}

// sessionStore resolves a session cookie to a user through the auth
// library. Sessions pinned to an API token (session links minted from a
// token) are kept here instead, since the library ties sessions to users.
type sessionStore struct {
	mu       sync.Mutex
	sessions map[string]session // keyed by cookie hash, used only without db
	ttl      time.Duration
	// liveTTL is the current sessions.max_lifetime; nil keeps ttl.
	liveTTL func() time.Duration
	lib     *authengine.Sessions
	// db keeps pinned sessions across a restart; nil keeps them in memory only.
	db PinnedSessionStore
	// onRevokeAll lets other credentials of a user end with their sessions.
	onRevokeAll func(userID string)
}

// newSessionStore builds a sessionStore. ttl <= 0 falls back to defaultSessionTTL.
func newSessionStore(ttl time.Duration) *sessionStore {
	if ttl <= 0 {
		ttl = defaultSessionTTL
	}
	return &sessionStore{sessions: make(map[string]session), ttl: ttl}
}

func (s *sessionStore) lifetime() time.Duration {
	if s.liveTTL != nil {
		if d := s.liveTTL(); d > 0 {
			return d
		}
	}
	return s.ttl
}

// createPinned mints a session for an API token principal: principalID names
// the originating token, not a users row, so abilities and displayName are
// carried on the session instead of resolved from a user record.
func (s *sessionStore) createPinned(principalID string, abilities []string, displayName string) (string, error) {
	token, err := randomToken()
	if err != nil {
		return "", fmt.Errorf("api: generate session token: %w", err)
	}
	now := time.Now()
	sess := session{
		userID:            principalID,
		principalType:     store.PrincipalTypeToken,
		pinnedAbilities:   abilities,
		pinnedDisplayName: displayName,
		expiresAt:         now.Add(s.lifetime()),
	}
	if s.db != nil {
		rec := store.PinnedSession{TokenHash: hashToken(token), PrincipalID: principalID, Abilities: abilities, DisplayName: displayName, CreatedAt: now, ExpiresAt: sess.expiresAt}
		if err := s.db.SavePinnedSession(context.Background(), rec); err != nil {
			return "", fmt.Errorf("api: persist pinned session: %w", err)
		}
		return token, nil
	}
	s.mu.Lock()
	s.sessions[hashToken(token)] = sess
	s.mu.Unlock()
	return token, nil
}

// lookup resolves token to the real user ID it authenticates as. A pinned
// session has no user row, so it reads as "not signed in" here; getPinnedCtx
// resolves that kind instead.
func (s *sessionStore) lookup(token string) (string, bool) {
	return s.lookupCtx(context.Background(), token)
}

// lookupCtx is lookup bound to a request, so its statements count toward that request.
func (s *sessionStore) lookupCtx(ctx context.Context, token string) (string, bool) {
	info, ok := s.lib.Lookup(ctx, token)
	return info.LegacyUserID, ok
}

// get returns the session record for token where a caller needs more than
// the user ID (handleGetSession also wants expiresAt).
func (s *sessionStore) get(token string) (session, bool) {
	info, ok := s.lib.Lookup(context.Background(), token)
	return session{userID: info.LegacyUserID, expiresAt: info.ExpiresAt}, ok
}

// resolve is get for callers that must tell "signed out" from "could not check".
func (s *sessionStore) resolve(ctx context.Context, token string) (session, bool, error) {
	info, ok, err := s.lib.Resolve(ctx, token)
	return session{userID: info.LegacyUserID, expiresAt: info.ExpiresAt}, ok, err
}

// pinnedFailure reports a pinned session read that failed, as opposed to found nothing.
func (s *sessionStore) pinnedFailure(ctx context.Context, token string) error {
	if s.db == nil {
		return nil
	}
	_, err := s.db.GetPinnedSession(ctx, hashToken(token))
	if errors.Is(err, store.ErrPinnedSessionNotFound) {
		return nil
	}
	return err
}

// getPinnedCtx is lookup's counterpart for a session minted from an API token.
// With a database it is always read from there, so a deleted row ends the session.
// It returns a read error (not "not found"), so a caller never takes a failed read for a miss.
func (s *sessionStore) getPinnedCtx(ctx context.Context, token string) (session, bool, error) {
	key := hashToken(token)
	if s.db != nil {
		rec, err := s.db.GetPinnedSession(ctx, key)
		if err != nil {
			if errors.Is(err, store.ErrPinnedSessionNotFound) {
				return session{}, false, nil
			}
			return session{}, false, err
		}
		// A lifetime shortened since the link was opened applies to it too.
		if !rec.CreatedAt.IsZero() && time.Since(rec.CreatedAt) > s.lifetime() {
			return session{}, false, nil
		}
		return session{userID: rec.PrincipalID, principalType: store.PrincipalTypeToken, pinnedAbilities: rec.Abilities, pinnedDisplayName: rec.DisplayName, expiresAt: rec.ExpiresAt}, true, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[key]
	if !ok {
		return session{}, false, nil
	}
	if time.Now().After(sess.expiresAt) {
		delete(s.sessions, key)
		return session{}, false, nil
	}
	return sess, true, nil
}

func (s *sessionStore) revoke(token string) {
	s.lib.Revoke(context.Background(), token)
	key := hashToken(token)
	if s.db != nil {
		_ = s.db.DeletePinnedSession(context.Background(), key)
	}
	s.mu.Lock()
	delete(s.sessions, key)
	s.mu.Unlock()
}

// revokeAllExcept ends every session of userID other than keepToken, never
// touching another user's.
func (s *sessionStore) revokeAllExcept(userID, keepToken string) error {
	return s.lib.RevokeAllExcept(context.Background(), userID, keepToken)
}

// revokeAll ends every session of userID, library and pinned alike. A failure
// on one side does not stop the other.
func (s *sessionStore) revokeAll(userID string) error {
	if s.onRevokeAll != nil && userID != "" {
		s.onRevokeAll(userID)
	}
	err := s.lib.RevokeAll(context.Background(), userID)
	if s.db != nil {
		err = errors.Join(err, s.db.DeletePinnedSessionsFor(context.Background(), userID))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, sess := range s.sessions {
		if sess.userID == userID {
			delete(s.sessions, key)
		}
	}
	return err
}

func randomToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// randomOpaqueID generates an opaque, URL-safe identifier with the given
// prefix, the same shape store.NewDeployAttemptID/randomTokenID use.
// Kept private to this package: only internal/api mints user/identity IDs.
func randomOpaqueID(prefix string) (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate %sid: %w", prefix, err)
	}
	return prefix + base64.RawURLEncoding.EncodeToString(buf), nil
}

type loginRequest struct {
	Email    string `json:"username"`
	Password string `json:"password"`
}

// loginResponse is either a completed sign-in (Email/DisplayName set,
// MFARequired omitted) or a "password checked out, now prove the second
// factor" signal (MFARequired true, MFAToken set, Email/DisplayName
// omitted): handleLogin, handleRegister, and the OAuth callbacks only
// ever produce the former; handleVerifyTwoFactor's own success response
// is the same struct in the same completed-sign-in shape.
type loginResponse struct {
	Email       string `json:"username,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	MFARequired bool   `json:"mfa_required,omitempty"`
	MFAToken    string `json:"mfa_token,omitempty"`
	// MFAEnabledAt is set only after a correct password, so the prompt can say since when.
	MFAEnabledAt *time.Time `json:"mfa_enabled_at,omitempty"`
	// ApprovalRequired means the password was right but this browser is new
	// and another session must approve it (login_approval.go).
	ApprovalRequired  bool       `json:"approval_required,omitempty"`
	ApprovalID        string     `json:"approval_id,omitempty"`
	ApprovalExpiresAt *time.Time `json:"approval_expires_at,omitempty"`
	// ApprovalMatch is the number the approving session must pick.
	ApprovalMatch int `json:"approval_match,omitempty"`
	// PasskeyOffer lets the client enrol a passkey without asking: only while
	// a passkey sign-in would still pass the new-device gate.
	PasskeyOffer bool `json:"passkey_offer,omitempty"`
	// PasswordChangeRequired means the session can only set a new password.
	PasswordChangeRequired bool `json:"password_change_required,omitempty"`
}

// signedInResponse is the body of a completed sign-in.
func signedInResponse(u store.User) loginResponse {
	return loginResponse{Email: u.Email, DisplayName: u.DisplayName, PasswordChangeRequired: u.PasswordChangeDue}
}

// handleLogin verifies an email/password against the users table and,
// on success, sets a session cookie. The wire field stays "username"
// (loginRequest.Email's json tag) for existing callers; email is simply
// what it means now. Same generic "invalid credentials" for unknown
// email or wrong password.
func (rt *Router) handleLogin(w http.ResponseWriter, r *http.Request) {
	if rt.refuseInsecureLogin(w, r) {
		return
	}
	rt.handleLibLogin(w, r)
}

// establishSession is the one place a session cookie gets created and
// last_login_at gets stamped: handleLogin, handleRegister, and the OAuth
// callback handlers all funnel through this, so every sign-in path
// shares identical session properties by construction.
func (rt *Router) establishSession(w http.ResponseWriter, r *http.Request, user store.User) error {
	return rt.establishLibSession(w, r, user)
}

// handleLogout revokes the session named by the request's cookie, if
// any, and clears the cookie client-side. Always succeeds: logging out
// with no session, or an already-expired one, isn't an error case.
func (rt *Router) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieName); err == nil {
		rt.sessions.revoke(c.Value)
	}
	setSessionCookie(w, r, "", time.Time{})
	w.WriteHeader(http.StatusNoContent)
}

// requireAuth wraps a handler so it only runs for a request carrying a
// valid, unexpired session cookie; on failure it writes 401 itself, so
// wrapped handlers never need to check auth themselves. Session-only,
// deliberately: used for routes (token management, logout) where a
// bearer token must never be able to act on another token's behalf.
func (rt *Router) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !rt.hasValidSession(r) {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		setServerVersionHeader(w)
		next(w, r)
	}
}

// authzDecision is the pluggable half of requireAbilityDecided: given a
// resolved principal (its kind, its own ID, and its flat Abilities),
// decide whether the gate passes. requireAbility's own decision is
// exactly hasAbility(abilities, required), unchanged from before this
// was factored out; requireAbilityForResource's decision additionally
// consults IAM policies (iam.go's authorizeResource) scoped to one
// resource. A non-nil error means the decision itself couldn't be made
// (e.g. a policy lookup failed) and the caller must fail closed (500,
// not "allow"), never silently fall back to treating it as a pass.
type authzDecision func(ctx context.Context, principalType, principalID string, abilities []string) (bool, error)

// requireAbility wraps a handler so it only runs for a request
// authenticated either by a valid session whose user's own Abilities
// grant required, or a bearer token whose stored abilities grant
// required. See requireAbilityDecided for the shared principal
// resolution both this and requireAbilityForResource build on.
func (rt *Router) requireAbility(required string, next http.HandlerFunc) http.HandlerFunc {
	return rt.requireAbilityDecided(required, func(ctx context.Context, principalType, principalID string, abilities []string) (bool, error) {
		// Demo visitor reads of root-only routes are decided as plain reads (see demoElevates).
		if required == AbilityRoot && rt.demoElevates(ctx, principalType, principalID) {
			return hasAbility(abilities, AbilityRead), nil
		}
		return hasAbility(abilities, required), nil
	}, next)
}

// requireAbilityForResource is requireAbility's resource-scoped
// counterpart: resourceFn extracts the resource identifier (e.g.
// "app:web") from the request, an explicit Deny policy on that
// resource always overrides even a caller with the base ability
// (iam.go's authorizeResource own evaluation order), and a caller
// without the base ability can still be granted access by an explicit
// Allow policy scoped to that one resource. A principal with no
// attached IAM policies behaves exactly like requireAbility, unchanged.
func (rt *Router) requireAbilityForResource(required string, resourceFn func(*http.Request) string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rt.aliasLocalNodePath(r)
		resource := resourceFn(r)
		// Owner keys of project and instance pipelines are not apps.
		if name, ok := strings.CutPrefix(resource, "app:"); ok && store.IsReservedPipelineOwner(name) {
			writeError(w, http.StatusNotFound, "app not found")
			return
		}
		var hidden bool
		decision := func(ctx context.Context, principalType, principalID string, abilities []string) (bool, error) {
			policies, err := rt.principalPolicies(ctx, principalType, principalID)
			if err != nil {
				return false, err
			}
			allowed, notVisible, err := rt.authorizeResourceInEnvironment(ctx, principalType, principalID, abilities, policies, required, resource)
			hidden = notVisible
			return allowed, err
		}
		hideFromRestricted := func(w http.ResponseWriter, r *http.Request) {
			if hidden {
				writeError(w, http.StatusNotFound, hiddenResourceMessage(resource))
				return
			}
			if rt.refuseLockedAppRoute(w, r, resource) {
				return
			}
			next(w, r)
		}
		rt.requireAbilityDecided(required, decision, hideFromRestricted)(w, r)
	}
}

// abilityReasons says why a route needs more than its verb suggests.
var abilityReasons = map[string]string{
	"POST /api/v1/private-networks/addresses/check": addressCheckNeedsRoot,
}

const addressCheckNeedsRoot = "the connection check runs probes inside the calling app's container, so it needs the same right as exec; listing without the check needs only read"

func lacksAbility(r *http.Request, subject, required string) string {
	msg := subject + " the required ability (needs " + required + ")"
	if why := abilityReasons[r.Pattern]; why != "" {
		msg += ": " + why
	}
	return msg
}

// requireAbilityDecided is requireAbility/requireAbilityForResource's
// shared core: resolve the caller (session cookie or bearer token),
// rate limit, load its stored abilities, then hand off to decide for
// the actual pass/fail call. Every other concern (rate limiting, token
// revoked/expired checks, the audit hook) lives here exactly once, so
// requireAbilityForResource can never accidentally skip one of them by
// drifting from a hand-copied duplicate.
//
// For any required ability above AbilityRead, this is also the single
// place an audit_log row gets written (audit.go's recordAudit): every
// gated route already flows through here to resolve its actor and
// pass/fail decision, so hooking observation in at this one seam covers
// every route by construction instead of needing a call added to each
// handler individually. The hook only ever observes, after the real
// decision above it already ran; it never influences whether a request
// passes or fails, and it still records a rejection (a 403 from the
// ability check below) the same as it records any other status.
func (rt *Router) requireAbilityDecided(required string, decide authzDecision, next http.HandlerFunc) http.HandlerFunc {
	direct := next
	next = rt.withBranchReadyGate(rt.withTeamGate(required, rt.withDomainClaimCaller(next)))
	return func(w http.ResponseWriter, r *http.Request) {
		rt.aliasLocalNodePath(r)
		if readOnlyLimited(r.Context()) && !ReadOnlyAllows(r, required) {
			writeError(w, http.StatusForbidden, "this connection is read only")
			return
		}
		// A worker's in-process principal never falls through to header based sign-in.
		if sc, ok := systemCallerFrom(r.Context()); ok {
			rt.serveSystemCaller(w, r, sc, required, direct)
			return
		}
		if pinned, found, usable := rt.pinnedSessionFor(r); found {
			if !usable {
				writeError(w, http.StatusUnauthorized, "session link token revoked or expired")
				return
			}
			if rt.apiRateLimit != nil {
				if allowed, retryAfter := rt.apiRateLimit.admit(w, rateLimitAbility(r, required), "session:"+pinned.userID); !allowed {
					writeRateLimited(w, retryAfter)
					return
				}
			}
			gated := func(w http.ResponseWriter, r *http.Request) {
				if rt.aiControlRejectsPinned(w, r, pinned.userID, required) {
					return
				}
				r, perr := rt.withPinnedAgent(r, pinned.userID)
				if perr != nil {
					rt.internalError(w, "api: pinned session agent lookup failed", perr)
					return
				}
				var stackOK bool
				if r, stackOK = rt.gateStackToken(w, r, pinned.userID); !stackOK {
					return
				}
				var pinnedSiteOK bool
				if r, pinnedSiteOK = rt.gateSiteToken(w, r, pinned.userID); !pinnedSiteOK {
					return
				}
				allowed, err := decide(r.Context(), store.PrincipalTypeToken, pinned.userID, pinned.pinnedAbilities)
				if err != nil {
					rt.internalError(w, "api: pinned session ability decision failed", err)
					return
				}
				if !allowed {
					writeError(w, http.StatusForbidden, lacksAbility(r, "this session link lacks", required))
					return
				}
				setServerVersionHeader(w)
				markTimingCaller(r, pinned.pinnedAbilities)
				next(w, r)
			}
			// actorType "token", not "session": a pinned session's real
			// identity is the API token it was minted from, and
			// auditActorName only trusts the passed-in name for that
			// actorType, using pinnedDisplayName instead of re-resolving a
			// (nonexistent) user record.
			rt.callAudited(w, r, required, "token", pinned.userID, pinned.pinnedDisplayName, gated)
			return
		}

		if userID, ok := rt.currentSessionUserID(r); ok {
			if rt.apiRateLimit != nil {
				if allowed, retryAfter := rt.apiRateLimit.admit(w, rateLimitAbility(r, required), "session:"+userID); !allowed {
					writeRateLimited(w, retryAfter)
					return
				}
			}
			gated := func(w http.ResponseWriter, r *http.Request) {
				user, err := rt.auth.GetUserByID(r.Context(), userID)
				if errors.Is(err, store.ErrUserNotFound) {
					writeError(w, http.StatusForbidden, lacksAbility(r, "your account lacks", required))
					return
				}
				if err != nil {
					rt.internalError(w, "api: session ability lookup failed", err)
					return
				}
				allowed, err := decide(r.Context(), store.PrincipalTypeUser, userID, user.Abilities)
				if err != nil {
					rt.internalError(w, "api: session ability decision failed", err)
					return
				}
				if !allowed {
					writeError(w, http.StatusForbidden, lacksAbility(r, "your account lacks", required))
					return
				}
				setServerVersionHeader(w)
				markTimingCaller(r, user.Abilities)
				next(w, r)
			}
			rt.callAudited(w, r, required, "session", userID, "", gated)
			return
		}

		token, ok := bearerToken(r)
		if !ok {
			if rt.apiRateLimit != nil {
				if allowed, retryAfter := rt.apiRateLimit.admit(w, rateLimitAbility(r, required), "ip:"+clientIP(r)); !allowed {
					writeRateLimited(w, retryAfter)
					return
				}
			}
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}

		// Keyed by the token's own hash, not its DB record ID: this runs
		// before the lookup below, so a leaked token gets throttled even
		// while repeatedly hitting an already-revoked or expired record.
		if rt.apiRateLimit != nil {
			if allowed, retryAfter := rt.apiRateLimit.admit(w, rateLimitAbility(r, required), "token:"+hashToken(token)); !allowed {
				writeRateLimited(w, retryAfter)
				return
			}
		}

		rec, err := rt.lookupBearerToken(r.Context(), token)
		if errors.Is(err, store.ErrAPITokenNotFound) {
			rt.rejectBadToken(r.Context(), w, r, token, "invalid token")
			return
		}
		if err != nil {
			rt.internalError(w, "api: token lookup failed", err)
			return
		}
		if rec.RevokedAt != nil {
			rt.rejectBadToken(r.Context(), w, r, token, "token revoked")
			return
		}
		if rec.ExpiresAt != nil && time.Now().After(*rec.ExpiresAt) {
			rt.rejectBadToken(r.Context(), w, r, token, "token expired")
			return
		}
		if gone, oerr := rt.tokenOwnerGone(r.Context(), rec); oerr != nil {
			rt.internalError(w, "api: token owner lookup failed", oerr)
			return
		} else if gone {
			writeError(w, http.StatusUnauthorized, "invalid token")
			return
		}
		if rt.tokenBindingRejects(w, r, rec) {
			return
		}
		r = rt.noteAITurnRequest(r, rec, required)
		r = rt.noteAgentRequest(r, rec)
		if rt.aiControlRejects(w, r, rec, required) {
			return
		}
		var stackOK bool
		if r, stackOK = rt.gateStackToken(w, r, rec.ID); !stackOK {
			return
		}
		var siteOK bool
		if r, siteOK = rt.gateSiteToken(w, r, rec.ID); !siteOK {
			return
		}
		abilities := rec.Abilities
		if stackVerbGranted(r) || rt.driftReadGranted(r, rec.ID) {
			// The stack gate (or the drift read grant) already bounded this one root route.
			abilities = append(slices.Clone(abilities), AbilityRoot)
		}
		// An attached allow policy must not lift an agent above its capped abilities.
		if rec.AgentID != "" && !hasAbility(abilities, required) {
			writeError(w, http.StatusForbidden, lacksAbility(r, "token lacks", required))
			return
		}
		allowed, err := decide(r.Context(), store.PrincipalTypeToken, rec.ID, abilities)
		if err != nil {
			rt.internalError(w, "api: token ability decision failed", err)
			return
		}
		if !allowed {
			writeError(w, http.StatusForbidden, lacksAbility(r, "token lacks", required))
			return
		}

		// Best-effort: an observability nicety, must never block or fail
		// the request it's authenticating.
		if terr := rt.tokens.TouchAPITokenLastUsed(r.Context(), rec.ID); terr != nil {
			rt.logger.Warn("api: touch token last_used_at failed", slog.String("error", terr.Error()), slog.String("token_id", rec.ID))
		}

		r = r.WithContext(withTokenIdentity(withAgentName(r.Context(), rec.AgentName), rec))
		setServerVersionHeader(w)
		rt.setTokenExpiryHeader(r.Context(), w, rec)
		markTimingCaller(r, rec.Abilities)
		rt.callAudited(w, r, required, "token", rec.ID, rec.Name, next)
	}
}

// tokenOwnerGone reports whether rec belongs to a user who no longer
// exists. Tokens with no owner (system-minted) are never gone.
func (rt *Router) tokenOwnerGone(ctx context.Context, rec *store.APIToken) (bool, error) {
	if rec.OwnerUserID == "" {
		return false, nil
	}
	_, err := rt.auth.GetUserByID(ctx, rec.OwnerUserID)
	if errors.Is(err, store.ErrUserNotFound) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("api: load token owner %q: %w", rec.OwnerUserID, err)
	}
	return rt.accountDisabled(ctx, rec.OwnerUserID), nil
}

// pinnedOrigin re-checks the API token a pinned session was minted from. ended marks a
// permanent cause; a lookup failure refuses the request without ending the session.
func (rt *Router) pinnedOrigin(ctx context.Context, tokenID string) (rec *store.APIToken, usable, ended bool) {
	rec, err := rt.tokens.GetAPITokenByID(ctx, tokenID)
	if err != nil {
		return nil, false, errors.Is(err, store.ErrAPITokenNotFound)
	}
	if rec.RevokedAt != nil || (rec.ExpiresAt != nil && !rec.ExpiresAt.After(time.Now())) {
		return nil, false, true
	}
	gone, err := rt.tokenOwnerGone(ctx, rec)
	if err != nil || gone {
		return nil, false, gone
	}
	if err := rt.bindAgent(ctx, rec); err != nil || rec.RevokedAt != nil {
		return nil, false, false
	}
	// A rotated token still works as a bearer during its grace period, its sessions do not.
	pending, err := rt.tokenStateLoad(ctx, tokenStateRotation)
	if err != nil {
		return nil, false, false
	}
	if _, rotated := pending[tokenID]; rotated {
		return nil, false, true
	}
	// A cookie cannot carry a token's network limit, so a limit added later ends the session.
	if s := rt.tokenNetworkDB(); s != nil {
		list, err := s.GetAPITokenNetworks(ctx, tokenID)
		if err != nil || len(list) > 0 {
			return nil, false, err == nil
		}
	}
	return rec, true, false
}

// callAudited runs next and, for every ability above AbilityRead
// (auditWorthy, audit.go), best-effort records who did what once next
// returns. actorName is the token's own stored Name for a token actor
// (already resolved by the caller above, no extra lookup needed) or
// empty for a session actor, resolved from the real user record lazily
// in auditActorName, only when a request actually needs auditing: a
// plain AbilityRead request never reaches the auditWorthy branch at
// all, so it never pays for that lookup.
func (rt *Router) callAudited(w http.ResponseWriter, r *http.Request, required, actorType, actorID, tokenName string, next http.HandlerFunc) {
	tagOnly := !auditWorthy(required) && !rt.sensitiveReadAudited(r) && actorType == "token" && mcpToolTag(r) != ""
	if !auditWorthy(required) && !rt.sensitiveReadAudited(r) && (!tagOnly || !mcpTagRowAllowed(actorID)) {
		next(w, r)
		return
	}

	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	record := func() {
		rt.recordCallAudit(rec, r, required, actorType, actorID, tokenName, tagOnly)
	}
	completed := false
	// A panic may follow a partial change or served data, so it keeps its row.
	defer func() {
		if p := recover(); p != nil {
			if !completed {
				if !rec.wroteHeader && !rec.hijacked {
					rec.status = http.StatusInternalServerError
				}
				record()
			}
			panic(p)
		}
	}()
	next(rec, r)
	completed = true
	record()
}

func isAbortPanic(p any) bool {
	err, ok := p.(error)
	return ok && errors.Is(err, http.ErrAbortHandler)
}

func (rt *Router) recordCallAudit(rec *statusRecorder, r *http.Request, required, actorType, actorID, tokenName string, tagOnly bool) {
	succeeded := rec.status < http.StatusBadRequest
	if succeeded && !tagOnly && rec.auditOnceKey == "" {
		rt.markSearchDirty()
		// Any audited mutation may change an app's status, so drop cached buckets.
		rt.statusBuckets.invalidate()
	}
	if succeeded && rec.auditOnceKey != "" && auditedRecently(actorType+"\x00"+actorID+"\x00"+rec.auditOnceKey) {
		return
	}

	// The handler already ran, so a disconnect must not lose its row.
	ctx := context.WithoutCancel(r.Context())
	actorName := rt.auditActorName(ctx, actorType, actorID, tokenName)
	rt.recordAuditDetail(ctx, r, required, actorType, actorID, actorName, rec.status, rec.auditProjectID, rec.auditAction, rec.auditDetail)
}

// callerHasAbility reports whether r's caller holds ability, the same
// session-or-token resolution requireAbility uses to gate a whole route,
// but usable mid-handler to gate one narrower action inside an
// already-authorized request (e.g. a route gated at AbilityDeploy that
// wants to additionally require AbilityReadSensitive before disclosing
// private data). A lookup failure, revoked, or expired token, or a
// session user lacking ability, all resolve to false: this gates
// something tighter than the route itself, so it must never fail open.
func (rt *Router) callerHasAbility(r *http.Request, ability string) bool {
	if v, ok := attentionViewerFrom(r.Context()); ok {
		return hasAbility(v.abilities, ability)
	}
	if ability == AbilityReadSensitive {
		if rec, restricted := rt.restrictedAgent(r); restricted && !rt.agentMayDisclose(r, rec) {
			return false
		}
	}
	if pinned, ok := rt.currentPinnedSession(r); ok {
		return hasAbility(pinned.pinnedAbilities, ability)
	}
	if userID, ok := rt.currentSessionUserID(r); ok {
		user, err := rt.auth.GetUserByID(r.Context(), userID)
		if err != nil {
			return false
		}
		return hasAbility(user.Abilities, ability)
	}
	token, ok := bearerToken(r)
	if !ok {
		return false
	}
	rec, err := rt.lookupBearerToken(r.Context(), token)
	if err != nil {
		return false
	}
	if rec.RevokedAt != nil || (rec.ExpiresAt != nil && time.Now().After(*rec.ExpiresAt)) {
		return false
	}
	if gone, oerr := rt.tokenOwnerGone(r.Context(), rec); oerr != nil || gone {
		return false
	}
	return hasAbility(rec.Abilities, ability)
}

// callerPrincipal resolves the requesting principal's type, ID and abilities
// for IAM policy filtering inside a list handler.
func (rt *Router) callerPrincipal(r *http.Request) (principalType, principalID string, abilities []string, err error) {
	if v, ok := attentionViewerFrom(r.Context()); ok {
		return v.principalType, v.principalID, v.abilities, nil
	}
	if pinned, ok := rt.currentPinnedSession(r); ok {
		abilities := pinned.pinnedAbilities
		if rec, hit := rt.pinnedTokenFor(r); hit {
			abilities = rt.clampToOwnerAbilities(r.Context(), rec.OwnerUserID, abilities)
		} else if rec, err := rt.tokens.GetAPITokenByID(r.Context(), pinned.userID); err == nil {
			abilities = rt.clampToOwnerAbilities(r.Context(), rec.OwnerUserID, abilities)
		}
		return store.PrincipalTypeToken, pinned.userID, abilities, nil
	}
	if userID, ok := rt.currentSessionUserID(r); ok {
		user, err := rt.auth.GetUserByID(r.Context(), userID)
		if err != nil {
			return "", "", nil, fmt.Errorf("api: load caller user %q: %w", userID, err)
		}
		return store.PrincipalTypeUser, userID, user.Abilities, nil
	}
	if token, ok := bearerToken(r); ok {
		rec, err := rt.lookupBearerToken(r.Context(), token)
		if err != nil {
			return "", "", nil, fmt.Errorf("api: load caller token: %w", err)
		}
		return store.PrincipalTypeToken, rec.ID, rec.Abilities, nil
	}
	return "", "", nil, errors.New("api: no authenticated principal on request")
}

// hasValidSession reports whether r carries a session cookie that
// resolves to a live session. Factored out of requireAuth so
// requireAbility can check it without duplicating the cookie-lookup
// dance.
// requireSessionOrPinned is requireAuth for routes that only act on the
// caller's own session cookie, so a session-link (pinned) session may use it.
func (rt *Router) requireSessionOrPinned(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, pinned := rt.currentPinnedSession(r); !pinned && !rt.hasValidSession(r) {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next(w, r)
	}
}

func (rt *Router) hasValidSession(r *http.Request) bool {
	_, ok := rt.currentSessionUserID(r)
	return ok
}

// currentSessionUserID returns the user ID and session token a request's
// session cookie resolves to, if any. handleChangePassword needs both:
// the user ID to load the account being changed, and the token so
// revokeAllExcept can leave this one session alone.
func (rt *Router) currentSessionUserID(r *http.Request) (userID string, ok bool) {
	if sid, watched := streamSessionFrom(r.Context()); watched {
		return rt.liveSessionUser(r.Context(), sid)
	}
	c, err := r.Cookie(sessionCookieName)
	if err != nil {
		return "", false
	}
	memo := authMemoFrom(r.Context())
	if v, hit := memo.userFor(c.Value); hit {
		return v.id, v.ok
	}
	userID, ok = rt.sessions.lookupCtx(r.Context(), c.Value)
	// A miss caused by a cancelled request is not an answer worth keeping.
	if ok || r.Context().Err() == nil {
		memo.storeUser(c.Value, userMemo{id: userID, ok: ok})
	}
	return userID, ok
}

// currentPinnedSession resolves r's session cookie to a pinned
// (token-principal) session whose origin token is still good, the
// requireAbilityDecided counterpart to currentSessionUserID.
func (rt *Router) currentPinnedSession(r *http.Request) (session, bool) {
	pinned, _, usable := rt.pinnedSessionFor(r)
	return pinned, usable
}

// pinnedSessionFor separates "no pinned session" (found false) from one whose origin
// token no longer allows it (usable false), which is never returned with abilities.
func (rt *Router) pinnedSessionFor(r *http.Request) (pinned session, found, usable bool) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil {
		return session{}, false, false
	}
	memo := authMemoFrom(r.Context())
	if v, hit := memo.pinnedFor(c.Value); hit {
		return v.sess, v.found, v.usable
	}
	v, cacheable := rt.resolvePinned(r, c.Value)
	if cacheable {
		memo.storePinned(c.Value, v)
	}
	return v.sess, v.found, v.usable
}

// pinnedTokenFor returns the origin token pinnedSessionFor already loaded for this request, if any.
func (rt *Router) pinnedTokenFor(r *http.Request) (*store.APIToken, bool) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil {
		return nil, false
	}
	v, hit := authMemoFrom(r.Context()).pinnedFor(c.Value)
	if !hit || !v.usable || v.rec == nil {
		return nil, false
	}
	return v.rec, true
}

func (rt *Router) resolvePinned(r *http.Request, cookie string) (pinnedMemo, bool) {
	pinned, ok, err := rt.sessions.getPinnedCtx(r.Context(), cookie)
	if err != nil {
		return pinnedMemo{}, false
	}
	if !ok {
		return pinnedMemo{}, r.Context().Err() == nil
	}
	rec, usable, ended := rt.pinnedOrigin(r.Context(), pinned.userID)
	if !usable {
		if ended {
			// The session is refused either way; this only removes its row.
			if err := rt.sessions.revokeAll(pinned.userID); err != nil {
				rt.logger.Warn("api: drop ended token sessions failed", slog.String("error", err.Error()))
			}
		}
		return pinnedMemo{found: true}, r.Context().Err() == nil
	}
	if !rt.pinnedInstanceOK(r, pinned.userID) {
		return pinnedMemo{found: true}, r.Context().Err() == nil
	}
	// Abilities follow the owner on every use, so an ended grant removes them at once.
	pinned.pinnedAbilities = rt.clampToOwnerAbilities(r.Context(), rec.OwnerUserID, pinned.pinnedAbilities)
	return pinnedMemo{sess: pinned, rec: rec, found: true, usable: true}, true
}

// callerAbilities resolves the requesting principal's own resolved
// abilities: a session's user.Abilities, or a bearer token's stored
// abilities. Handlers that hand out access to someone else (e.g.
// handleCreateInvite) use this to cap what they can grant at what they
// hold themselves. Only meaningful behind requireAbility, which already
// verified the request is authenticated one way or the other.
func (rt *Router) callerAbilities(r *http.Request) ([]string, error) {
	if pinned, ok := rt.currentPinnedSession(r); ok {
		return pinned.pinnedAbilities, nil
	}
	if userID, ok := rt.currentSessionUserID(r); ok {
		user, err := rt.auth.GetUserByID(r.Context(), userID)
		if err != nil {
			return nil, fmt.Errorf("api: load caller user %q: %w", userID, err)
		}
		return user.Abilities, nil
	}
	if token, ok := bearerToken(r); ok {
		rec, err := rt.lookupBearerToken(r.Context(), token)
		if err != nil {
			return nil, fmt.Errorf("api: load caller token: %w", err)
		}
		return rec.Abilities, nil
	}
	return nil, errors.New("api: no authenticated principal on request")
}

// bearerToken extracts the token from a "Bearer <token>" Authorization
// header, case-insensitively on the scheme per RFC 6750, empty/absent
// header reported as not-present rather than an error: the caller
// (requireAbility) treats "no token" and "malformed header" identically,
// both mean "not authenticated this way, try the next thing" (there is
// no next thing here, but the shape matches how a future auth method
// would compose).
func bearerToken(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(h) <= len(prefix) || !strings.EqualFold(h[:len(prefix)], prefix) {
		return "", false
	}
	token := strings.TrimSpace(h[len(prefix):])
	if token == "" {
		return "", false
	}
	return token, true
}

// hashToken returns the hex-encoded SHA-256 digest of a plaintext API
// token, the only form ever persisted (store.APIToken.TokenHash).
func hashToken(plaintext string) string {
	return tokenhash.Sum(plaintext)
}

type registerRequest struct {
	Email      string `json:"username"`
	Password   string `json:"password"`
	SetupToken string `json:"setup_token"`
}

// handleRegister handles POST /api/v1/auth/register: creates the first
// user of an empty instance, root-scoped, and only for a caller holding
// the one-time setup token (EnsureSetupToken). Everyone after that comes
// from OAuth, invites, or POST /api/v1/auth/users. The single-first-user
// index (migrations/0035) closes the concurrent-registration race.
func (rt *Router) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.Email == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "username and password are required")
		return
	}
	email, emailOK := cleanEmailInput(w, req.Email)
	if !emailOK {
		return
	}
	req.Email = email
	n, err := rt.auth.CountUsers(r.Context())
	if err != nil {
		rt.internalError(w, "api: register: count users failed", err)
		return
	}
	if n > 0 {
		writeError(w, http.StatusConflict, "an account already exists; sign in instead")
		return
	}
	guessKey := clientIP(r)
	if allowed, retry := rt.setupTokenGuess.allow(guessKey); !allowed {
		writeRateLimited(w, retry)
		return
	}
	ok, err := rt.setupTokenValid(req.SetupToken)
	if err != nil {
		rt.internalError(w, "api: register: read setup token failed", err)
		return
	}
	if !ok {
		rt.setupTokenGuess.recordFailure(guessKey)
		writeError(w, http.StatusForbidden, "a valid setup token is required; print it on the server with the setup-token subcommand")
		return
	}
	if msg := rt.passwordProblem(r.Context(), "password", req.Password, req.Email); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	rt.libRegister(w, r, req)
}

// BootstrapAdmin ensures at least one user exists, creating one from
// username/password if none does yet, with AbilityRoot: it's the only
// user on the instance, so it has to be. No-op once any user exists, so a
// restart with the same env vars never resets a changed password.
// username becomes the new user's email verbatim (no "@" required),
// matching migrations/0035's backfill leniency for a pre-existing
// admin_user row.
func BootstrapAdmin(ctx context.Context, s AuthStore, username, password string) error {
	n, err := s.CountUsers(ctx)
	if err != nil {
		return fmt.Errorf("api: bootstrap admin: count existing: %w", err)
	}
	if n > 0 {
		return nil // already bootstrapped
	}
	if username == "" || password == "" {
		return fmt.Errorf("api: bootstrap admin: no user account exists and no username/password were provided")
	}

	hash, err := hashPassword(password)
	if err != nil {
		return fmt.Errorf("api: bootstrap admin: hash password: %w", err)
	}
	id, err := randomOpaqueID("user_")
	if err != nil {
		return fmt.Errorf("api: bootstrap admin: generate user id: %w", err)
	}
	hashStr := string(hash)
	user := store.User{
		ID:           id,
		Email:        username,
		DisplayName:  username,
		PasswordHash: &hashStr,
		Abilities:    []string{AbilityRoot},
		IsFirstUser:  true,
		CreatedAt:    time.Now(),
	}
	if err := s.CreateUser(ctx, user); err != nil {
		// Losing a concurrent bootstrap race isn't a real failure: "at
		// least one user exists" is what this function promises either way.
		if errors.Is(err, store.ErrFirstUserExists) || errors.Is(err, store.ErrUserEmailExists) {
			return nil
		}
		return fmt.Errorf("api: bootstrap admin: save: %w", err)
	}
	if msg := WeakPasswordWarning(password, username); msg != "" {
		slog.Warn("api: bootstrap admin has a weak password, change it after signing in", slog.String("reason", msg))
	}
	return nil
}

// withDomainClaimCaller lets the store apply the root-only domain rules and
// the scoped project's team on every write path, not only the handlers that check them.
func (rt *Router) withDomainClaimCaller(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			next(w, r.WithContext(withCloudflareCaller(r.Context(), func() bool { return rt.callerIsRoot(r) })))
			return
		}
		// Resolved here, not lazily: the store asks inside a write transaction, where a lookup would wait on its lock.
		root := rt.callerIsRoot(r)
		ctx := store.WithDomainClaimCaller(withCloudflareCaller(r.Context(), func() bool { return root }), func() bool { return root }, defaultProjectFor(r, ""))
		ctx = withAppViewer(ctx, func(app string) bool {
			canSee := rt.appCanSee(r)
			return canSee != nil && canSee(app)
		})
		next(w, r.WithContext(store.WithPlatformHosts(ctx, rt.platformHostSet)))
	}
}
