package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/accesspolicy"
	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/store"
)

const accessPolicyTouchEvery = 30 * time.Second

// AccessPolicyStore is the persistence the session policy needs. *store.DB satisfies it.
type AccessPolicyStore interface {
	ListSessionPolicies(ctx context.Context) ([]store.SessionPolicy, error)
	SessionPoliciesForUser(ctx context.Context, userID string) ([]store.SessionPolicy, error)
	GetSessionPolicy(ctx context.Context, teamID string) (store.SessionPolicy, error)
	SaveSessionPolicy(ctx context.Context, p store.SessionPolicy) error
	DeleteSessionPolicy(ctx context.Context, teamID string) error
	GetSessionActivity(ctx context.Context, sessionID string) (store.SessionActivity, error)
	TouchSessionActivity(ctx context.Context, sessionID, userID string, now time.Time) error
	SetSessionMethod(ctx context.Context, sessionID, userID, method string, now time.Time) error
	SetSessionRemembered(ctx context.Context, sessionID, userID string, now time.Time) error
	ClearSessionRemembered(ctx context.Context, sessionID string) error
	CountSessionsPastLimits(ctx context.Context, now time.Time, normal, remembered store.SessionCutoffs) (int, error)
	TeamMemberRole(ctx context.Context, teamID, userID string) (string, error)
}

// touchCache throttles last-seen writes to one per session per interval.
type touchCache struct {
	mu   sync.Mutex
	last map[string]time.Time
}

func (c *touchCache) forget(sessionID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.last, sessionID)
}

func (c *touchCache) due(sessionID string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last == nil || len(c.last) > 10000 {
		c.last = map[string]time.Time{}
	}
	if t, ok := c.last[sessionID]; ok && now.Sub(t) < accessPolicyTouchEvery {
		return false
	}
	c.last[sessionID] = now
	return true
}

type policySubject struct {
	userID    string
	sessionID string
	token     string
	// passwordDue marks a session opened with a temporary password.
	passwordDue bool
}

// subjectOf names the user a request acts for: a session's user, or a
// bearer token's owner. Unauthenticated and ownerless requests have none.
// An error means unknown: the caller must refuse, or a failed read would skip every limit.
func (rt *Router) subjectOf(r *http.Request) (policySubject, error) {
	ctx := r.Context()
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		if rt.libSessions != nil {
			info, ok, err := rt.libSessions.Resolve(ctx, c.Value)
			if err != nil {
				return policySubject{}, fmt.Errorf("resolve session: %w", err)
			}
			if ok {
				return policySubject{userID: info.LegacyUserID, sessionID: info.SessionID, token: c.Value, passwordDue: info.PasswordChangeDue}, nil
			}
		}
		pinned, ok, err := rt.sessions.getPinnedCtx(ctx, c.Value)
		if err != nil {
			return policySubject{}, fmt.Errorf("read pinned session: %w", err)
		}
		if ok {
			rec, err := rt.tokens.GetAPITokenByID(ctx, pinned.userID)
			if err == nil {
				return policySubject{userID: rec.OwnerUserID}, nil
			}
			if !errors.Is(err, store.ErrAPITokenNotFound) {
				return policySubject{}, fmt.Errorf("read pinned session token: %w", err)
			}
		}
	}
	if raw, ok := bearerToken(r); ok && !strings.HasPrefix(r.URL.Path, scimBasePath+"/") {
		rec, err := rt.lookupBearerToken(ctx, raw)
		if err == nil {
			return policySubject{userID: rec.OwnerUserID}, nil
		}
		if !errors.Is(err, store.ErrAPITokenNotFound) {
			return policySubject{}, fmt.Errorf("read bearer token: %w", err)
		}
	}
	return policySubject{}, nil
}

// effectiveRules merges the policies of every team the user is in.
func (rt *Router) effectiveRules(ctx context.Context, userID string) (accesspolicy.Rules, error) {
	stored, err := rt.accessPolicy.SessionPoliciesForUser(ctx, userID)
	if err != nil {
		return accesspolicy.Rules{}, err
	}
	return accesspolicy.Merge(toPolicies(stored))
}

func toPolicies(stored []store.SessionPolicy) []accesspolicy.Policy {
	out := make([]accesspolicy.Policy, 0, len(stored))
	for _, p := range stored {
		out = append(out, accesspolicy.Policy{IdleTimeout: p.IdleTimeout, MaxLifetime: p.MaxLifetime, IPAllowlist: p.IPAllowlist, RequireMFA: p.RequireMFA,
			MaxSessions: p.MaxSessions, RejectOnLimit: p.OnLimit == store.SessionOnLimitReject})
	}
	return out
}

func peerTrusted(a netip.Addr) bool {
	if a.IsLoopback() && loopbackTrusted() {
		return true
	}
	return peerIsTrustedProxy(&http.Request{RemoteAddr: net.JoinHostPort(a.String(), "0")})
}

// policyClientAddr is the caller's address, honoring X-Forwarded-For only from trusted proxies.
func policyClientAddr(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	if ingressHopOf(r).tunnel {
		return peer.Unmap()
	}
	trusted := peerTrusted
	if requestFromIngress(r) {
		// Only the marked hop itself is trusted; earlier hops still need peerTrusted.
		marked := peer.Unmap()
		trusted = func(a netip.Addr) bool { return a == marked || peerTrusted(a) }
	}
	return accesspolicy.ClientAddr(peer, strings.Join(r.Header.Values("X-Forwarded-For"), ","), trusted)
}

// mfaExempt lists what a user without a second factor may still reach when
// MFA is required: enough to enroll one, see why, and sign out.
func mfaExempt(r *http.Request) bool {
	p := r.URL.Path
	switch {
	case p == "/api/v1/auth/session", p == "/api/v1/auth/logout", p == "/api/v1/brand",
		p == "/api/v1/security/session-policy/effective",
		p == "/api/v1/auth/2fa" || strings.HasPrefix(p, "/api/v1/auth/2fa/"),
		p == "/api/v1/auth/passkeys" || strings.HasPrefix(p, "/api/v1/auth/passkeys/"):
		return true
	}
	return !strings.HasPrefix(p, "/api/")
}

// hasSecondFactor reports whether the user enrolled TOTP or a passkey.
func (rt *Router) hasSecondFactor(ctx context.Context, userID string) (bool, error) {
	totp, err := rt.totpEnabled(ctx, userID)
	if err != nil || totp {
		return totp, err
	}
	if rt.mfaLib == nil || rt.mfaLib.mfa == nil || !rt.mfaLib.mfa.PasskeysAvailable() {
		return false, nil
	}
	keys, err := rt.mfaLib.mfa.PasskeyList(ctx, userID)
	if errors.Is(err, authengine.ErrNotMapped) {
		return false, nil
	}
	return len(keys) > 0, err
}

func writePolicyRefusal(w http.ResponseWriter, status int, v accesspolicy.Verdict, msg string) {
	writeJSON(w, status, map[string]string{"error": msg, "code": string(v)})
}

// accessPolicyMiddleware enforces session policy on every authenticated
// request, before any handler runs. Any failure to evaluate refuses the request.
func (rt *Router) accessPolicyMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sub, err := rt.subjectOf(r)
		if err != nil {
			rt.policyLog(err)("api: caller lookup failed, refusing", slog.String("error", err.Error()))
			writePolicyRefusal(w, http.StatusServiceUnavailable, "session_policy_unavailable", "the session policy could not be evaluated")
			return
		}
		if sub.passwordDue && refusePasswordDue(w, r) {
			return
		}
		if rt.accessPolicy == nil {
			if err := rt.expireRoleGrants(r, sub.userID); err != nil {
				rt.policyLog(err)("api: role grant expiry failed, refusing", slog.Any("error", err))
				writePolicyRefusal(w, http.StatusServiceUnavailable, "session_policy_unavailable", "role grants could not be evaluated")
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if err := rt.expireRoleGrants(r, sub.userID); err != nil {
			rt.policyLog(err)("api: role grant expiry failed, refusing", slog.String("user_id", sub.userID), slog.Any("error", err))
			writePolicyRefusal(w, http.StatusServiceUnavailable, "session_policy_unavailable", "role grants could not be evaluated")
			return
		}
		if sub.userID == "" {
			next.ServeHTTP(w, r)
			return
		}
		ctx := r.Context()
		rules, err := rt.effectiveRules(ctx, sub.userID)
		if err != nil {
			rt.policyLog(err)("api: session policy unavailable, refusing", slog.String("user_id", sub.userID), slog.String("error", err.Error()))
			writePolicyRefusal(w, http.StatusServiceUnavailable, "session_policy_unavailable", "the session policy could not be evaluated")
			return
		}
		if !rules.IPAllowed(policyClientAddr(r)) {
			writePolicyRefusal(w, http.StatusForbidden, accesspolicy.AddressNotAllowed, "your network address is not allowed by the session policy")
			return
		}
		if sub.sessionID != "" && !rt.checkSessionRules(w, r, sub, rules) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (rt *Router) checkSessionRules(w http.ResponseWriter, r *http.Request, sub policySubject, rules accesspolicy.Rules) bool {
	ctx := r.Context()
	now := time.Now()
	act, err := rt.accessPolicy.GetSessionActivity(ctx, sub.sessionID)
	if err != nil {
		rt.policyLog(err)("api: session activity unavailable, refusing", slog.String("user_id", sub.userID), slog.String("error", err.Error()))
		writePolicyRefusal(w, http.StatusServiceUnavailable, "session_policy_unavailable", "the session policy could not be evaluated")
		return false
	}
	if rules, err = rt.withInstanceLimits(ctx, rules, act.Remembered); err != nil {
		rt.policyLog(err)("api: session limits unavailable, refusing", slog.String("user_id", sub.userID), slog.String("error", err.Error()))
		writePolicyRefusal(w, http.StatusServiceUnavailable, "session_policy_unavailable", "the session policy could not be evaluated")
		return false
	}
	if !rt.checkSessionBinding(w, r, sub, act) {
		return false
	}
	if v := rules.SessionAge(now, act.CreatedAt, act.LastSeenAt, act.Seen); v != accesspolicy.Allowed {
		rt.sessions.revoke(sub.token)
		setSessionCookie(w, r, "", time.Time{})
		writePolicyRefusal(w, http.StatusUnauthorized, v, "your session ended under the session policy: sign in again")
		return false
	}
	// Tracked even without an idle rule, so turning one on later does not end sessions in use.
	if countsAsActivity(r) {
		rt.touchSession(ctx, sub.userID, sub.sessionID, now)
	}
	if !rt.enforceSessionCap(w, r, sub, rules, now) {
		return false
	}
	// After refusePasswordDue only the change itself is left, which must not wait for a second factor.
	exempt := sub.passwordDue || mfaExempt(r)
	if act.Method != signInMethodSAML && !exempt && (rt.rootPasskeyHeld(w, r, sub.userID) || rt.rolePasskeyHeld(w, r, sub.userID)) {
		return false
	}
	if !rules.RequireMFA || act.Method == signInMethodSAML || exempt {
		return true
	}
	ok, err := rt.hasSecondFactor(ctx, sub.userID)
	if err != nil {
		rt.policyLog(err)("api: second factor lookup failed, refusing", slog.String("user_id", sub.userID), slog.String("error", err.Error()))
		writePolicyRefusal(w, http.StatusServiceUnavailable, "session_policy_unavailable", "the session policy could not be evaluated")
		return false
	}
	if !ok {
		writePolicyRefusal(w, http.StatusForbidden, accesspolicy.MFAEnrollmentNeeds, "the session policy requires two-factor sign-in: add an authenticator app or a passkey under Settings, Account")
		return false
	}
	return true
}

// touchSession restarts a session's idle clock, at most once per interval. Callers check the live
// limits first, so a session already past them is never revived.
func (rt *Router) touchSession(ctx context.Context, userID, sessionID string, now time.Time) {
	if !rt.policyTouches.due(sessionID, now) {
		return
	}
	if err := rt.accessPolicy.TouchSessionActivity(ctx, sessionID, userID, now); err != nil {
		rt.logger.Warn("api: touch session activity failed", slog.String("user_id", userID), slog.String("error", err.Error()))
	}
}

// enforceSessionCap applies per-team session caps, which the library's single global cap cannot express.
// Failing to list sessions refuses the request.
func (rt *Router) enforceSessionCap(w http.ResponseWriter, r *http.Request, sub policySubject, rules accesspolicy.Rules, now time.Time) bool {
	if rules.MaxSessions <= 0 || rt.libSessions == nil || !rt.policyCapChecks.due(sub.sessionID, now) {
		return true
	}
	ctx := r.Context()
	list, err := rt.libSessions.ListUserSessions(ctx, sub.userID, sub.token)
	if err != nil {
		rt.policyLog(err)("api: session cap check failed, refusing", slog.String("user_id", sub.userID), slog.String("error", err.Error()))
		rt.policyCapChecks.forget(sub.sessionID)
		writePolicyRefusal(w, http.StatusServiceUnavailable, "session_policy_unavailable", "the session policy could not be evaluated")
		return false
	}
	if len(list) > rules.MaxSessions {
		if list, err = rt.dropSessionsPastLimits(ctx, sub, list); err != nil {
			rt.policyLog(err)("api: session cap check failed, refusing", slog.String("user_id", sub.userID), slog.String("error", err.Error()))
			rt.policyCapChecks.forget(sub.sessionID)
			writePolicyRefusal(w, http.StatusServiceUnavailable, "session_policy_unavailable", "the session policy could not be evaluated")
			return false
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if !list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].CreatedAt.Before(list[j].CreatedAt)
		}
		return list[i].ID < list[j].ID
	})
	rank := -1
	for i := range list {
		if list[i].ID == sub.sessionID {
			rank = i
		}
	}
	if rank < 0 {
		return true
	}
	verdict := rules.OverCap(rank, len(list))
	if !rules.RejectOnLimit {
		for i := 0; i < len(list)-rules.MaxSessions; i++ {
			if list[i].ID == sub.sessionID {
				continue
			}
			if _, err := rt.libSessions.RevokeUserSession(ctx, sub.userID, list[i].ID); err != nil {
				rt.logger.Warn("api: evict session over cap failed", slog.String("user_id", sub.userID), slog.String("error", err.Error()))
			}
		}
	}
	switch verdict {
	case accesspolicy.Allowed:
		return true
	case accesspolicy.SessionEvicted:
		rt.sessions.revoke(sub.token)
		setSessionCookie(w, r, "", time.Time{})
		writePolicyRefusal(w, http.StatusUnauthorized, verdict, "your session ended because a newer sign-in replaced it under the session limit: sign in again")
	default:
		rt.sessions.revoke(sub.token)
		setSessionCookie(w, r, "", time.Time{})
		writePolicyRefusal(w, http.StatusConflict, verdict, "the session limit for your account is reached: end another session, then sign in again")
	}
	return false
}

// dropSessionsPastLimits ends the user's other sessions that are over their live limits, so a
// session that can no longer be used does not take a place under the cap.
func (rt *Router) dropSessionsPastLimits(ctx context.Context, sub policySubject, list []authengine.SessionView) ([]authengine.SessionView, error) {
	kept := make([]authengine.SessionView, 0, len(list))
	for _, s := range list {
		if s.ID != sub.sessionID {
			v, err := rt.sessionLimitVerdict(ctx, sub.userID, s.ID)
			if err != nil {
				return nil, err
			}
			if v != accesspolicy.Allowed {
				if _, err := rt.libSessions.RevokeUserSession(ctx, sub.userID, s.ID); err != nil {
					rt.logger.Warn("api: end session past its limits failed", slog.String("user_id", sub.userID), slog.String("error", err.Error()))
				}
				continue
			}
		}
		kept = append(kept, s)
	}
	return kept, nil
}

// policyLog keeps browser aborts out of ERROR: the request is still refused either way.
func (rt *Router) policyLog(err error) func(string, ...any) {
	if clientGone(err) {
		return rt.logger.Debug
	}
	return rt.logger.Error
}
