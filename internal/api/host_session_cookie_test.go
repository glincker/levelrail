package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHostSessionCookie(t *testing.T) {
	https := httptest.NewRequest(http.MethodGet, "https://panel.example.com/", nil)
	rec := httptest.NewRecorder()
	setSessionCookie(rec, https, "tok", time.Now().Add(time.Hour))
	if got := rec.Result().Cookies(); len(got) != 1 || got[0].Name != hostSessionCookieName || !got[0].Secure || got[0].Domain != "" {
		t.Fatalf("https cookies = %+v", got)
	}
	rec = httptest.NewRecorder()
	setSessionCookie(rec, httptest.NewRequest(http.MethodGet, "http://10.0.0.1/", nil), "tok", time.Now().Add(time.Hour))
	if got := rec.Result().Cookies(); len(got) != 2 || got[0].Name != sessionCookieName || got[0].Value != "tok" {
		t.Fatalf("http cookies = %+v", got)
	}

	var seen []string
	h := hostSessionCookieMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		for _, c := range r.Cookies() {
			seen = append(seen, c.Name+"="+c.Value)
		}
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Cookie", sessionCookieName+"=planted; "+hostSessionCookieName+"=real")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if len(seen) != 1 || seen[0] != sessionCookieName+"=real" {
		t.Fatalf("cookies = %v", seen)
	}
}

func TestHTTPLoginAndLogoutExpireHostSessionCookie(t *testing.T) {
	overHTTP := httptest.NewRequest(http.MethodGet, "http://10.0.0.1/", nil)
	first := httptest.NewRecorder()
	setSessionCookie(first, httptest.NewRequest(http.MethodGet, "https://panel.example.com/", nil), "old", time.Now().Add(time.Hour))
	for name, token := range map[string]string{"login": "new", "logout": ""} {
		rec := httptest.NewRecorder()
		setSessionCookie(rec, overHTTP, token, time.Now().Add(time.Hour))
		var host *http.Cookie
		for _, c := range rec.Result().Cookies() {
			if c.Name == hostSessionCookieName {
				host = c
			}
		}
		if host == nil || host.MaxAge >= 0 || !host.Secure || host.Path != "/" || first.Result().Cookies()[0].Name != host.Name {
			t.Fatalf("%s: stale %s not expired: %+v", name, hostSessionCookieName, host)
		}
	}
}

func TestCrossOriginResourcePolicyAndCacheDefault(t *testing.T) {
	h := securityHeadersMiddleware(false)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{})
	}))
	for path, want := range map[string]string{"/api/v1/apps": "same-origin", "/api/v1/apps/a/badge.svg": "", "/public/status.rss": ""} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if got := rec.Header().Get("Cross-Origin-Resource-Policy"); got != want {
			t.Errorf("%s: CORP = %q, want %q", path, got, want)
		}
		if got := rec.Header().Get("Cache-Control"); got != "private, no-cache" {
			t.Errorf("%s: Cache-Control = %q", path, got)
		}
	}
}
