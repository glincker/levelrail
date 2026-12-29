package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/web"
)

const (
	authStateAuthenticated = "authenticated"
	authStateAnonymous     = "anonymous"
	authStateUnknown       = "unknown"
)

// dashboardPublicPaths mirrors the SPA's routes that work without a session.
var dashboardPublicPaths = map[string]bool{
	"/login": true, "/reset-password": true, "/forgot-password": true, "/accept-invite": true,
	"/sign-in-alert": true, "/accept-team-invite": true, "/oauth/complete": true,
}

// shellAuthMeta is the whole of what the HTML may say about a session.
type shellAuthMeta struct {
	State       string `json:"state"`
	Username    string `json:"username,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	ExpiresAt   string `json:"expires_at,omitempty"`
	NeedsSetup  *bool  `json:"needs_setup,omitempty"`

	PasswordChangeRequired bool `json:"password_change_required,omitempty"`
}

// DashboardAuthGate settles sign-in before the app shell is sent. apiHandler
// must be the full API chain so the answer matches what the client would get.
func (rt *Router) DashboardAuthGate(apiHandler, shell http.Handler) http.Handler {
	// ref: 72c04d4b75b8
	hook := func(w http.ResponseWriter, r *http.Request) (string, bool) {
		return rt.resolveShellAuth(apiHandler, w, r)
	}
	return hostSessionCookieMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		shell.ServeHTTP(w, r.WithContext(web.WithShellHook(r.Context(), hook)))
	}))
}

// resolveShellAuth returns the meta content to inject, or handled when it already answered.
func (rt *Router) resolveShellAuth(apiHandler http.Handler, w http.ResponseWriter, r *http.Request) (string, bool) {
	w.Header().Add("Vary", "Cookie")
	if r.Method != http.MethodGet || isPrefetch(r) {
		return "", false
	}
	if c, err := r.Cookie(sessionCookieName); err != nil || c.Value == "" {
		return "", false
	}
	limit := rt.shellSectionTimeout(r)
	status, header, body := replayGet(apiHandler, r, "/api/v1/auth/session", limit)
	// The gate never ends a session: only a good answer may set a cookie.
	if status == http.StatusOK {
		for _, c := range header.Values("Set-Cookie") {
			w.Header().Add("Set-Cookie", c)
		}
	}
	meta := shellAuthMeta{State: authStateUnknown}
	// Only a 401 ends a session: 403, 429, 5xx and timeouts stay undecided for the client to retry.
	switch status {
	case http.StatusOK:
		var s sessionInfoResponse
		if json.Unmarshal(body, &s) == nil {
			meta = shellAuthMeta{State: authStateAuthenticated, Username: s.Email, DisplayName: s.DisplayName, ExpiresAt: s.ExpiresAt, PasswordChangeRequired: s.PasswordChangeRequired}
		}
	case http.StatusUnauthorized:
		if r.Header.Get("Sec-Fetch-Dest") == "document" && !dashboardPublicPaths[strings.TrimSuffix(r.URL.Path, "/")] {
			redirectSignedOut(w, r)
			return "", true
		}
		meta.State = authStateAnonymous
		if code, _, b := replayGet(apiHandler, r, "/api/v1/auth/setup-status", limit); code == http.StatusOK {
			var s setupStatusResponse
			if json.Unmarshal(b, &s) == nil {
				meta.NeedsSetup = &s.NeedsSetup
			}
		}
	}
	out, err := json.Marshal(meta)
	if err != nil {
		return "", false
	}
	return string(out), false
}

func redirectSignedOut(w http.ResponseWriter, r *http.Request) {
	q := url.Values{"signed_out": {"session"}}
	target := r.URL.EscapedPath()
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	if back := safeLoginReturn(target); back != "" {
		q.Set("redirect", back)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	http.Redirect(w, r, "/login?"+q.Encode(), http.StatusFound)
}

// safeLoginReturn mirrors the client's safeReturnPath: same-origin absolute paths only.
func safeLoginReturn(p string) string {
	if p == "/" || !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || p == "/login" || strings.HasPrefix(p, "/login?") {
		return ""
	}
	if strings.ContainsFunc(p, func(c rune) bool { return c == '\\' || c < 0x20 || c == 0x7f }) {
		return ""
	}
	return p
}

func isPrefetch(r *http.Request) bool {
	for _, h := range []string{"Sec-Purpose", "Purpose", "X-Moz"} {
		v := strings.ToLower(r.Header.Get(h))
		if strings.Contains(v, "prefetch") || strings.Contains(v, "prerender") {
			return true
		}
	}
	return false
}

// replayGet runs one GET through the API chain as the caller. Status 0 means no answer in time.
func replayGet(h http.Handler, r *http.Request, path string, limit time.Duration) (int, http.Header, []byte) {
	status, header, body, _ := replayGetCapped(h, r, path, limit, 0)
	return status, header, body
}

// replayGetCapped is replayGet that stops buffering past maxBytes (0 means no cap)
// and reports tooLarge, so a huge answer is never held whole.
func replayGetCapped(h http.Handler, r *http.Request, path string, limit time.Duration, maxBytes int) (status int, header http.Header, body []byte, tooLarge bool) {
	// Only the ingress hop is carried over, so client IP and TLS are judged as for the outer request.
	base := carryUserCache(context.WithValue(context.Background(), ingressHopKey{}, ingressHopOf(r)), r)
	ctx, cancel := context.WithTimeout(carryListSnapshot(base, r), limit)
	defer cancel()
	stop := context.AfterFunc(r.Context(), cancel)
	defer stop()
	sub, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	if err != nil {
		return 0, http.Header{}, nil, false
	}
	sub.Host, sub.RemoteAddr, sub.TLS = r.Host, r.RemoteAddr, r.TLS
	for k, v := range r.Header {
		switch http.CanonicalHeaderKey(k) {
		case "If-None-Match", "If-Modified-Since", "Accept-Encoding", "Range":
			continue
		}
		sub.Header[k] = v
	}
	rec := &shellSectionWriter{header: http.Header{}, max: maxBytes}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			if recover() != nil {
				rec.status = http.StatusInternalServerError
			}
		}()
		h.ServeHTTP(rec, sub)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
	// An answer produced under an expired context is not trustworthy.
	if ctx.Err() != nil {
		return 0, http.Header{}, nil, false
	}
	if rec.status == 0 {
		rec.status = http.StatusOK
	}
	return rec.status, rec.header, rec.body.Bytes(), rec.over
}
