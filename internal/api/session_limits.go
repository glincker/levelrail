package api

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/accesspolicy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// rememberSessionCookie carries the sign-in form's "Keep me signed in" choice through every
	// sign-in path. It is a preference, not a credential: sessions.remember_days decides if it counts.
	rememberSessionCookie = "remember_session"
	sessionStatusPath     = "/api/v1/auth/session/status"
	sessionExtendPath     = "/api/v1/auth/session/extend"
)

// countsAsActivity is false for the routes that read or restart the idle clock themselves.
func countsAsActivity(r *http.Request) bool {
	return r.URL.Path != sessionStatusPath && r.URL.Path != sessionExtendPath
}

// instanceSessionLimits are the live instance wide limits; team policies can only tighten them.
type instanceSessionLimits struct {
	Lifetime     time.Duration
	Idle         time.Duration // 0 means no idle limit
	RememberDays int
	RememberIdle time.Duration // idle limit of a remembered session, 0 means none
	MaxPerUser   int
	Notice       time.Duration
}

// sessionLimits reads the instance limits. An error means unknown, and callers on the request path refuse.
func (rt *Router) sessionLimits(ctx context.Context) (instanceSessionLimits, error) {
	out := instanceSessionLimits{Lifetime: rt.sessionLifetime()}
	if rt.runtimeSettings == nil {
		return out, nil
	}
	values := map[string]string{}
	for _, key := range runtimesettings.SessionPolicyKeys() {
		v, err := rt.runtimeSettings.ValueChecked(ctx, key)
		if err != nil {
			return instanceSessionLimits{}, err
		}
		values[key] = v
	}
	if d, err := time.ParseDuration(values[runtimesettings.KeySessionsMaxLifetime]); err == nil && d > 0 {
		out.Lifetime = d
	}
	out.Idle, _ = time.ParseDuration(values[runtimesettings.KeySessionsIdleTimeout])
	if out.Idle >= runtimesettings.SessionLimitCeiling {
		out.Idle = 0
	}
	out.RememberIdle, _ = time.ParseDuration(values[runtimesettings.KeySessionsRememberIdle])
	if out.RememberIdle >= runtimesettings.SessionLimitCeiling {
		out.RememberIdle = 0
	}
	out.Notice, _ = time.ParseDuration(values[runtimesettings.KeySessionsExpiryNotice])
	days, _ := strconv.Atoi(values[runtimesettings.KeySessionsRememberDays])
	out.RememberDays = runtimesettings.ClampLimit(runtimesettings.KeySessionsRememberDays, days)
	// A default nobody chose must not lengthen sessions somebody shortened.
	if rt.rememberDaysUnchosen(ctx) && (rt.runtimeSettings.Source(ctx, runtimesettings.KeySessionsMaxLifetime) != runtimesettings.SourceDefault ||
		rt.runtimeSettings.Source(ctx, runtimesettings.KeySessionsIdleTimeout) != runtimesettings.SourceDefault) {
		out.RememberDays = 0
	}
	perUser, _ := strconv.Atoi(values[runtimesettings.KeySessionsMaxPerUser])
	out.MaxPerUser = runtimesettings.ClampLimit(runtimesettings.KeySessionsMaxPerUser, perUser)
	return out, nil
}

func (rt *Router) rememberDaysUnchosen(ctx context.Context) bool {
	return rt.runtimeSettings.Source(ctx, runtimesettings.KeySessionsRememberDays) == runtimesettings.SourceDefault
}

// remembers reports whether a remembered session gets more time than a normal one.
func (l instanceSessionLimits) remembers() bool {
	return time.Duration(l.RememberDays)*24*time.Hour > l.Lifetime
}

func (l instanceSessionLimits) lifetime(remembered bool) time.Duration {
	if remembered && l.remembers() {
		return time.Duration(l.RememberDays) * 24 * time.Hour
	}
	return l.Lifetime
}

// policy is the instance limits as one more policy to merge, so the strictest rule wins.
func (l instanceSessionLimits) policy(remembered bool) accesspolicy.Policy {
	p := accesspolicy.Policy{IdleTimeout: l.Idle, MaxLifetime: l.lifetime(remembered), MaxSessions: l.MaxPerUser}
	if remembered && l.remembers() {
		p.IdleTimeout = l.RememberIdle
	}
	return p
}

// withInstanceLimits tightens team rules with the instance limits. For sessions only, never tokens.
func (rt *Router) withInstanceLimits(ctx context.Context, rules accesspolicy.Rules, remembered bool) (accesspolicy.Rules, error) {
	lim, err := rt.sessionLimits(ctx)
	if err != nil {
		return accesspolicy.Rules{}, err
	}
	return rules.Tighten(lim.policy(remembered)), nil
}

// pinnedLifetime is the live lifetime of a session minted from an API token; it is never remembered or extended.
func (rt *Router) pinnedLifetime() time.Duration {
	lim, err := rt.sessionLimits(context.Background())
	if err != nil {
		return rt.sessionLifetime()
	}
	return lim.Lifetime
}

type neverRememberKey struct{}

// withoutRemember marks a sign-in that did not come from the sign-in form, so a leftover
// "Keep me signed in" cookie cannot lengthen it.
func withoutRemember(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), neverRememberKey{}, true))
}

func wantsRemember(r *http.Request) bool {
	if never, _ := r.Context().Value(neverRememberKey{}).(bool); never || loginLinkFrom(r.Context()) != "" {
		return false
	}
	c, err := r.Cookie(rememberSessionCookie)
	return err == nil && c.Value == "1"
}

// startSessionClock gives a new session its live lifetime and returns when it ends. On any failure
// the session keeps the shorter normal rules, which every request checks anyway.
func (rt *Router) startSessionClock(w http.ResponseWriter, r *http.Request, userID, token string) time.Time {
	now := time.Now()
	asked := wantsRemember(r)
	if _, err := r.Cookie(rememberSessionCookie); err == nil {
		http.SetCookie(w, &http.Cookie{Name: rememberSessionCookie, Path: "/", MaxAge: -1, SameSite: http.SameSiteLaxMode, Secure: requestIsHTTPS(r)}) //nolint:gosec // clears a preference written by the sign-in page, so it is not HttpOnly
	}
	// The browser going away must not leave a session with half of its limits written.
	ctx := context.WithoutCancel(r.Context())
	lim, err := rt.sessionLimits(ctx)
	if err != nil {
		rt.logger.Warn("api: session limits unavailable at sign-in", slog.String("user_id", userID), slog.String("error", err.Error()))
		return now.Add(rt.sessions.ttl)
	}
	remembered := asked && lim.remembers() && rt.markRemembered(ctx, userID, token, now)
	ends := now.Add(lim.lifetime(remembered))
	if err := rt.libSessions.SetSessionExpiry(ctx, token, ends); err != nil {
		rt.logger.Warn("api: set session expiry failed", slog.String("user_id", userID), slog.String("error", err.Error()))
	}
	return ends
}

func (rt *Router) markRemembered(ctx context.Context, userID, token string, now time.Time) bool {
	sid, ok := rt.libSessions.SessionIDFor(ctx, token)
	if !ok || rt.accessPolicy == nil {
		return false
	}
	if err := rt.accessPolicy.SetSessionRemembered(ctx, sid, userID, now); err != nil {
		rt.logger.Warn("api: remember session failed", slog.String("user_id", userID), slog.String("error", err.Error()))
		return false
	}
	return true
}

// sessionLimitVerdict judges one session against its user's live team and instance limits.
func (rt *Router) sessionLimitVerdict(ctx context.Context, userID, sessionID string) (accesspolicy.Verdict, error) {
	act, err := rt.accessPolicy.GetSessionActivity(ctx, sessionID)
	if err != nil {
		return "", err
	}
	rules, err := rt.effectiveRules(ctx, userID)
	if err != nil {
		return "", err
	}
	if rules, err = rt.withInstanceLimits(ctx, rules, act.Remembered); err != nil {
		return "", err
	}
	return rules.SessionAge(time.Now(), act.CreatedAt, act.LastSeenAt, act.Seen), nil
}

// sessionPastLimits reports whether the session behind token is over its live limits, for streams
// that outlive the request check. An unreadable policy keeps the stream; the next request refuses.
func (rt *Router) sessionPastLimits(ctx context.Context, userID, sessionID string) bool {
	if rt.accessPolicy == nil {
		return false
	}
	// The request's memo would pin the first last-seen time for the whole stream.
	v, err := rt.sessionLimitVerdict(authMemoBypass(ctx), userID, sessionID)
	return err == nil && v != accesspolicy.Allowed
}

// sessionStatusResource is when the caller's own session ends and why.
type sessionStatusResource struct {
	ServerTime    time.Time  `json:"server_time"`
	EndsAt        time.Time  `json:"ends_at"`
	Reason        string     `json:"reason"` // idle or lifetime
	ExpiresAt     time.Time  `json:"expires_at"`
	IdleExpiresAt *time.Time `json:"idle_expires_at,omitempty"`
	NoticeSeconds int        `json:"notice_seconds"`
	Remembered    bool       `json:"remembered"`
	// CanExtend is false once only the maximum lifetime is left, which nothing extends.
	CanExtend bool `json:"can_extend"`
}

func sessionStatusOf(now, libExpires time.Time, act store.SessionActivity, rules accesspolicy.Rules, notice time.Duration) sessionStatusResource {
	hard := libExpires
	if rules.MaxLifetime > 0 {
		if end := act.CreatedAt.Add(rules.MaxLifetime); end.Before(hard) {
			hard = end
		}
	}
	out := sessionStatusResource{ServerTime: now.UTC(), EndsAt: hard.UTC(), Reason: "lifetime", ExpiresAt: hard.UTC(),
		NoticeSeconds: int(notice.Seconds()), Remembered: act.Remembered}
	if rules.IdleTimeout > 0 {
		last := act.LastSeenAt
		if !act.Seen {
			last = act.CreatedAt
		}
		idle := last.Add(rules.IdleTimeout).UTC()
		out.IdleExpiresAt = &idle
		if idle.Before(hard) {
			out.EndsAt, out.Reason, out.CanExtend = idle, "idle", true
		}
	}
	return out
}

// callerSessionStatus reads the caller's own session; it writes the error itself.
func (rt *Router) callerSessionStatus(w http.ResponseWriter, r *http.Request) (policySubject, sessionStatusResource, bool) {
	sub, err := rt.subjectOf(r)
	if err != nil {
		rt.internalError(w, "api: session status: read session failed", err)
		return sub, sessionStatusResource{}, false
	}
	if !rt.signedInUserSession(r) || sub.sessionID == "" {
		writeError(w, http.StatusForbidden, "only a signed-in dashboard session has a session status")
		return sub, sessionStatusResource{}, false
	}
	if !rt.accessPolicyReady(w) {
		return sub, sessionStatusResource{}, false
	}
	ctx := r.Context()
	info, live, err := rt.libSessions.Resolve(ctx, sub.token)
	if err != nil {
		rt.internalError(w, "api: session status: read session failed", err)
		return sub, sessionStatusResource{}, false
	}
	if !live {
		writeError(w, http.StatusUnauthorized, msgAuthRequired)
		return sub, sessionStatusResource{}, false
	}
	act, err := rt.accessPolicy.GetSessionActivity(ctx, sub.sessionID)
	if err != nil {
		rt.internalError(w, "api: session status: read activity failed", err)
		return sub, sessionStatusResource{}, false
	}
	lim, err := rt.sessionLimits(ctx)
	if err != nil {
		rt.internalError(w, "api: session status: read limits failed", err)
		return sub, sessionStatusResource{}, false
	}
	rules, err := rt.effectiveRules(ctx, sub.userID)
	if err != nil {
		rt.internalError(w, "api: session status: read policy failed", err)
		return sub, sessionStatusResource{}, false
	}
	return sub, sessionStatusOf(time.Now(), info.ExpiresAt, act, rules.Tighten(lim.policy(act.Remembered)), lim.Notice), true
}

// handleSessionStatus handles GET /api/v1/auth/session/status. Asking does not
// count as activity, so the dashboard can watch the clock without resetting it.
func (rt *Router) handleSessionStatus(w http.ResponseWriter, r *http.Request) {
	if _, st, ok := rt.callerSessionStatus(w, r); ok {
		writeJSON(w, http.StatusOK, st)
	}
}

// handleExtendSession restarts the idle clock of the caller's own session. The
// maximum lifetime never moves.
func (rt *Router) handleExtendSession(w http.ResponseWriter, r *http.Request) {
	sub, before, ok := rt.callerSessionStatus(w, r)
	if !ok {
		return
	}
	if err := rt.accessPolicy.TouchSessionActivity(r.Context(), sub.sessionID, sub.userID, time.Now()); err != nil {
		rt.internalError(w, "api: extend session failed", err)
		return
	}
	_, after, ok := rt.callerSessionStatus(w, r)
	if !ok {
		return
	}
	rt.recordAccountActionDetail(r, sub.userID, true, accountEventSessionExtended, http.StatusOK,
		"ends "+before.EndsAt.Format(time.RFC3339)+" -> "+after.EndsAt.Format(time.RFC3339))
	writeJSON(w, http.StatusOK, after)
}
