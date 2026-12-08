package api

import (
	"log/slog"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/accesspolicy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	accountEventSessionBinding = "account.session_binding_changed"
	bindingTrackerMax          = 10000
)

// bindingMismatch is the last change seen on one session, kept in memory
// because it only matters while the session is live.
type bindingMismatch struct {
	reason string
	now    string
	at     time.Time
}

// bindingTracker is process wide: session ids are random, so one map is
// safe, and it spares the Router a new field.
var bindingTracker = struct {
	mu sync.Mutex
	m  map[string]bindingMismatch
}{m: map[string]bindingMismatch{}}

// recordBindingMismatch stores the change and reports whether it is new for the session.
func recordBindingMismatch(sessionID, reason, now string, at time.Time) bool {
	// ref: 0c127c8c94cc
	bindingTracker.mu.Lock()
	defer bindingTracker.mu.Unlock()
	if len(bindingTracker.m) > bindingTrackerMax {
		bindingTracker.m = map[string]bindingMismatch{}
	}
	prev, ok := bindingTracker.m[sessionID]
	if ok && prev.reason == reason && prev.now == now {
		return false
	}
	bindingTracker.m[sessionID] = bindingMismatch{reason: reason, now: now, at: at}
	return true
}

func lastBindingMismatch(sessionID string) (bindingMismatch, bool) {
	bindingTracker.mu.Lock()
	defer bindingTracker.mu.Unlock()
	m, ok := bindingTracker.m[sessionID]
	return m, ok
}

func forgetBindingMismatch(sessionID string) {
	bindingTracker.mu.Lock()
	defer bindingTracker.mu.Unlock()
	delete(bindingTracker.m, sessionID)
}

// sessionBinding is the coarse binding shown on a session: never a full address or user agent.
type sessionBinding struct {
	Browser    string     `json:"browser"`
	Network    string     `json:"network"`
	Mismatch   string     `json:"mismatch,omitempty"`
	MismatchAt *time.Time `json:"mismatch_at,omitempty"`
}

func fingerprintOf(userAgent, ip string) accesspolicy.Fingerprint {
	addr, _ := netip.ParseAddr(ip)
	return accesspolicy.NewFingerprint(userAgent, addr)
}

// sessionBindingView builds the binding block for the sessions list.
func sessionBindingView(sessionID, userAgent, ip string) *sessionBinding {
	fp := fingerprintOf(userAgent, ip)
	out := &sessionBinding{Browser: fp.Label(), Network: fp.Network}
	if m, ok := lastBindingMismatch(sessionID); ok {
		at := m.at
		out.Mismatch, out.MismatchAt = m.reason, &at
	}
	return out
}

// bindingMode is the live sessions.binding value; anything unknown means off.
func (rt *Router) bindingMode(r *http.Request) string {
	if rt.runtimeSettings == nil {
		return accesspolicy.BindingOff
	}
	switch v := rt.runtimeSettings.String(r.Context(), runtimesettings.KeySessionsBinding); v {
	case accesspolicy.BindingWarn, accesspolicy.BindingRequire:
		return v
	}
	return accesspolicy.BindingOff
}

// checkSessionBinding compares the request with the fingerprint of the
// session as loaded; it returns false after answering the request.
func (rt *Router) checkSessionBinding(w http.ResponseWriter, r *http.Request, sub policySubject, act store.SessionActivity) bool {
	mode := rt.bindingMode(r)
	if mode == accesspolicy.BindingOff {
		return true
	}
	bound := fingerprintOf(act.UserAgent, act.IP)
	addr, _ := netip.ParseAddr(clientIP(r))
	now := accesspolicy.NewFingerprint(r.UserAgent(), addr)
	reason := bound.Compare(now)
	if reason == accesspolicy.BindingSame {
		return true
	}
	if mode == accesspolicy.BindingRequire {
		rt.sessions.revoke(sub.token)
		forgetBindingMismatch(sub.sessionID)
		setSessionCookie(w, r, "", time.Time{})
		rt.recordBindingEvent(r, sub, reason, bound, now, "ended")
		writePolicyRefusal(w, http.StatusUnauthorized, accesspolicy.SessionRebindRequired, "your browser or network changed since you signed in: sign in again")
		return false
	}
	if recordBindingMismatch(sub.sessionID, reason, now.Network+"|"+now.Family, time.Now().UTC()) {
		rt.recordBindingEvent(r, sub, reason, bound, now, "warned")
	}
	return true
}

func (rt *Router) recordBindingEvent(r *http.Request, sub policySubject, reason string, bound, now accesspolicy.Fingerprint, outcome string) {
	rt.logger.Warn("api: session binding changed", slog.String("user_id", sub.userID), slog.String("reason", reason), slog.String("outcome", outcome))
	detail := reason + ": " + bound.Label() + " " + bound.Network + " -> " + now.Label() + " " + now.Network + " (" + outcome + ")"
	rt.recordAccountActionDetail(r, sub.userID, true, accountEventSessionBinding, http.StatusOK, detail)
}
