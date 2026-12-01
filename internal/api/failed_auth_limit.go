package api

import (
	"context"
	"net/http"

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

// rejectBadToken answers a failed bearer attempt: 429 once the address and token prefix spent the failure budget, else 401.
// Only failures are counted, so a valid token from the same address is never throttled.
func (rt *Router) rejectBadToken(ctx context.Context, w http.ResponseWriter, r *http.Request, token, msg string) {
	prefix := token
	if len(prefix) > failedAuthPrefixLen {
		prefix = prefix[:failedAuthPrefixLen]
	}
	if ok, retry := rt.failedAuth().allow("bad:" + clientIP(r) + "|" + prefix); !ok {
		rt.noteFailedAuthThrottled(ctx, r)
		writeRateLimited(w, retry)
		return
	}
	writeError(w, http.StatusUnauthorized, msg)
}

// noteFailedAuthThrottled is a hook point for audit; kept empty until the anomaly feed takes it.
func (rt *Router) noteFailedAuthThrottled(context.Context, *http.Request) {}
