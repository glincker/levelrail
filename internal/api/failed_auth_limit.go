package api

import (
	"context"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// failedAuthPrefixLen keeps guessing attempts that share a token family in one bucket.
const failedAuthPrefixLen = 6

// failedAuth builds the failed bearer limiter on first use so routers without settings still get the registry default.
func (rt *Router) failedAuth() *apiRateLimiter {
	rt.failedAuthOnce.Do(func() {
		def := runtimesettings.ClampLimit(runtimesettings.KeyAPIRateLimitFailedAuth, 0)
		l := newAPIRateLimiter(def)
		if rt.runtimeSettings != nil {
			rt.limitSource(l, runtimesettings.KeyAPIRateLimitFailedAuth)
		}
		rt.failedAuthLimit = l
	})
	return rt.failedAuthLimit
}

// failedBearerThrottled counts one failed bearer attempt and, once the address and token prefix spent
// the budget, answers 429 and reports true. Only failures are counted, so a valid token is never throttled.
func (rt *Router) failedBearerThrottled(ctx context.Context, w http.ResponseWriter, r *http.Request, token string) bool {
	prefix := token
	if len(prefix) > failedAuthPrefixLen {
		prefix = prefix[:failedAuthPrefixLen]
	}
	if ok, retry := rt.failedAuth().allow("bad:" + clientIP(r) + "|" + prefix); !ok {
		rt.noteFailedAuthThrottled(ctx, r)
		writeRateLimited(w, retry)
		return true
	}
	return false
}

// rejectBadToken answers a failed bearer attempt: 429 once throttled, else 401.
func (rt *Router) rejectBadToken(ctx context.Context, w http.ResponseWriter, r *http.Request, token, msg string) {
	if rt.failedBearerThrottled(ctx, w, r, token) {
		return
	}
	writeError(w, http.StatusUnauthorized, msg)
}

// auditFailedAuthThrottled is the audit action written when a client address is throttled.
const auditFailedAuthThrottled = "auth.failed_bearer_throttled"

// noteFailedAuthThrottled writes one audit row per address per minute, so an attack cannot flood the log.
func (rt *Router) noteFailedAuthThrottled(_ context.Context, r *http.Request) {
	if ok, _ := rt.failedAuthAuditLimiter().allow("audit:" + clientIP(r)); !ok {
		return
	}
	rt.recordAuthAudit(r, "", auditFailedAuthThrottled, http.StatusTooManyRequests, nil)
	// Only the address is recorded, never the token.
	rt.sec.failures.addEvent(anomalyKindBearerIP, clientIP(r), time.Now())
}

func (rt *Router) failedAuthAuditLimiter() *apiRateLimiter {
	rt.failedAuthAuditOnce.Do(func() { rt.failedAuthAudit = newAPIRateLimiter(1) })
	return rt.failedAuthAudit
}
