package api

import (
	"net/http"
	"net/url"
)

const (
	passwordDueCode    = "password_change_required"
	passwordDueMessage = "this account has a temporary password: open the dashboard and set a new one first"
)

// passwordDueRoutes is all a session opened with a temporary password may
// reach: who it is, setting a new password, signing in or out, and what the
// sign-in screen shows. Everything else is refused, new routes included.
var passwordDueRoutes = map[string]struct{}{ //nolint:gosec // route paths, not credentials
	"GET /api/v1/auth/session":          {},
	"GET /api/v1/auth/session/status":   {},
	"PUT /api/v1/auth/password":         {},
	"POST /api/v1/auth/logout":          {},
	"POST /api/v1/auth/login":           {},
	"POST /api/v1/auth/2fa/verify":      {},
	"POST /api/v1/auth/forgot-password": {},
	"POST /api/v1/auth/reset-password":  {},
	"GET /api/v1/auth/login-options":    {},
	"GET /api/v1/auth/setup-status":     {},
	"GET /api/v1/brand":                 {},
	"GET /api/v1/demo":                  {},
	"GET /healthz":                      {},
	"GET /readyz":                       {},
}

// refusePasswordDue answers a request a session with a temporary password may
// not make and reports whether it did.
func refusePasswordDue(w http.ResponseWriter, r *http.Request) bool {
	// ref: 1d0c539de938
	method := r.Method
	if method == http.MethodHead {
		method = http.MethodGet
	}
	if _, ok := passwordDueRoutes[method+" "+r.URL.Path]; ok {
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	// A browser on its way to a protected app continues there after the change.
	if r.URL.Path == "/gate/login" && method == http.MethodGet {
		w.Header().Set("Location", "/set-password?"+url.Values{"redirect": {r.URL.RequestURI()}}.Encode())
		w.WriteHeader(http.StatusFound)
		return true
	}
	writePolicyRefusal(w, http.StatusForbidden, passwordDueCode, passwordDueMessage)
	return true
}
