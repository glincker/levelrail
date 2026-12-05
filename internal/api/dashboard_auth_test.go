package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/glincker/levelrail/web"
)

func gateShell() http.Handler {
	return web.HandlerFromFS(fstest.MapFS{
		"dist/index.html":    {Data: []byte("<html><head><title>x</title></head><body></body></html>")},
		"dist/theme-init.js": {Data: []byte("1")},
	}, testBrand(), web.HeadOptions{})
}

func gateGet(h http.Handler, method, target, cookie string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: cookie}) //nolint:gosec // request cookie
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

var documentNav = map[string]string{"Sec-Fetch-Dest": "document"}

func TestDashboardAuthGateSessions(t *testing.T) {
	rt, db := newTestRouter(t)
	valid := loginTestSession(t, rt, db).Value
	h := rt.DashboardAuthGate(rt.Handler(), gateShell())

	rec := gateGet(h, "GET", "/apps/web?tab=env", "dead", documentNav)
	if rec.Code != http.StatusFound {
		t.Fatalf("dead cookie = %d %s", rec.Code, rec.Body.String())
	}
	if loc := rec.Header().Get("Location"); loc != "/login?redirect=%2Fapps%2Fweb%3Ftab%3Denv&signed_out=session" {
		t.Errorf("Location = %q", loc)
	}
	if c := rec.Header().Get("Set-Cookie"); c != "" {
		t.Errorf("the gate must not touch the cookie: %q", c)
	}

	rec = gateGet(h, "GET", "/apps", valid, documentNav)
	body := rec.Body.String()
	for _, want := range []string{`<meta name="app-auth" content="`, "authenticated", "expires_at"} {
		if rec.Code != http.StatusOK || !strings.Contains(body, want) {
			t.Fatalf("valid cookie = %d, missing %q in %s", rec.Code, want, body)
		}
	}
	if strings.Contains(body, valid) || strings.Contains(body, "has_password") {
		t.Errorf("meta carries more than it should: %s", body)
	}
	assertInjectedHeaders(t, rec)

	for name, tc := range map[string]struct {
		path    string
		headers map[string]string
	}{
		"public path":  {"/login", documentNav},
		"oauth finish": {"/oauth/complete", documentNav},
		"not document": {"/apps", map[string]string{"Sec-Fetch-Dest": "empty"}},
		"no fetch dst": {"/apps", nil},
	} {
		rec = gateGet(h, "GET", tc.path, "dead", tc.headers)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "anonymous") || !strings.Contains(rec.Body.String(), "needs_setup") {
			t.Errorf("%s = %d %s", name, rec.Code, rec.Body.String())
		}
		assertInjectedHeaders(t, rec)
	}

	rec = gateGet(h, "GET", "/apps", "", documentNav)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "app-auth") || rec.Header().Get("ETag") == "" ||
		rec.Header().Get("Cache-Control") != "no-cache" || !strings.Contains(strings.Join(rec.Header().Values("Vary"), ","), "Cookie") {
		t.Errorf("no cookie: %d %v %s", rec.Code, rec.Header(), rec.Body.String())
	}
}

func assertInjectedHeaders(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if cc := rec.Header().Get("Cache-Control"); cc != "private, no-store" {
		t.Errorf("Cache-Control = %q", cc)
	}
	if et := rec.Header().Get("ETag"); et != "" {
		t.Errorf("ETag = %q", et)
	}
	if v := strings.Join(rec.Header().Values("Vary"), ","); !strings.Contains(v, "Cookie") {
		t.Errorf("Vary = %q", v)
	}
}

func TestDashboardAuthGateSkipsAndUnknown(t *testing.T) {
	rt, _ := newTestRouter(t)
	calls := 0
	status := http.StatusInternalServerError
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if status == 0 {
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
	})
	h := rt.DashboardAuthGate(api, gateShell())

	for _, tc := range []struct {
		method, path string
		headers      map[string]string
	}{
		{"HEAD", "/apps", documentNav},
		{"GET", "/theme-init.js", nil},
		{"GET", "/assets/missing-abcdefgh.js", nil},
		{"GET", "/manifest.webmanifest", nil},
		{"GET", "/apps", map[string]string{"Sec-Purpose": "prefetch"}},
	} {
		gateGet(h, tc.method, tc.path, "dead", tc.headers)
	}
	if calls != 0 {
		t.Fatalf("skipped requests replayed the session %d times", calls)
	}
	for _, s := range []int{http.StatusInternalServerError, http.StatusTooManyRequests, http.StatusForbidden} {
		status = s
		rec := gateGet(h, "GET", "/apps", "dead", documentNav)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "unknown") || rec.Header().Get("Set-Cookie") != "" {
			t.Errorf("status %d: %d %v %s", s, rec.Code, rec.Header(), rec.Body.String())
		}
		assertInjectedHeaders(t, rec)
	}

	status = 0
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	r := httptest.NewRequestWithContext(ctx, "GET", "/apps", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "dead"}) //nolint:gosec // request cookie
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "unknown") {
		t.Errorf("timeout: %d %s", rec.Code, rec.Body.String())
	}
}

func TestDashboardAuthGateEscapesAndRedirectSafety(t *testing.T) {
	rt, _ := newTestRouter(t)
	api := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, sessionInfoResponse{Email: `a"><script>x</script>`, DisplayName: "n"})
	})
	rec := gateGet(rt.DashboardAuthGate(api, gateShell()), "GET", "/apps", "c", documentNav)
	if strings.Contains(rec.Body.String(), "<script>") {
		t.Errorf("unescaped meta: %s", rec.Body.String())
	}
	for in, want := range map[string]string{"/": "", "//evil.example/x": "", `/a\b`: "", "/login": "", "/apps": "/apps"} {
		if got := safeLoginReturn(in); got != want {
			t.Errorf("safeLoginReturn(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSessionCookieHonoursForcedSecure(t *testing.T) {
	t.Setenv("APP_COOKIE_SECURE", "true")
	rec := httptest.NewRecorder()
	setSessionCookie(rec, httptest.NewRequest("GET", "http://dash.example/", nil), "tok", time.Now().Add(time.Hour))
	if c := rec.Header().Get("Set-Cookie"); !strings.Contains(c, "Secure") {
		t.Errorf("cookie not Secure: %q", c)
	}
}

func TestDashboardAuthGateLookupFailureIsUnknown(t *testing.T) {
	rt, db := newTestRouter(t)
	valid := loginTestSession(t, rt, db).Value
	h := rt.DashboardAuthGate(rt.Handler(), gateShell())
	if _, err := db.Exec(`ALTER TABLE theauth_sessions RENAME TO theauth_sessions_gone`); err != nil {
		t.Fatal(err)
	}
	rec := gateGet(rt.Handler(), "GET", "/api/v1/auth/session", valid, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("session = %d %s", rec.Code, rec.Body.String())
	}
	rec = gateGet(h, "GET", "/apps", valid, documentNav)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), authStateUnknown) || rec.Header().Get("Set-Cookie") != "" {
		t.Fatalf("gate = %d cookie=%q %s", rec.Code, rec.Header().Get("Set-Cookie"), rec.Body.String())
	}
}

func TestReplayGetIgnoresAnswerAfterTimeout(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
		w.WriteHeader(http.StatusUnauthorized)
	})
	r := httptest.NewRequest(http.MethodGet, "/apps", nil)
	for range 50 {
		if code, _, _ := replayGet(h, r, "/api/v1/auth/session", time.Millisecond); code != 0 {
			t.Fatalf("status = %d, want 0", code)
		}
	}
}
