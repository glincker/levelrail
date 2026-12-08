package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	bindChrome126 = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.6478.55 Safari/537.36"
	bindChrome127 = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/127.0.1.2 Safari/537.36"
	bindFirefox   = "Mozilla/5.0 (X11; Linux x86_64; rv:128.0) Gecko/20100101 Firefox/128.0"
)

func bindingSignIn(t *testing.T, rt *Router, remote, ua string) *http.Cookie {
	t.Helper()
	body := strings.NewReader(`{"username":"` + testAdminUsername + `","password":"` + testAdminPassword + `"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", body)
	req.RemoteAddr = remote
	req.Header.Set("User-Agent", ua)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName && c.Value != "" {
			return c
		}
	}
	t.Fatalf("no session cookie: %d %s", rec.Code, rec.Body)
	return nil
}

func bindingGet(rt *Router, c *http.Cookie, remote, ua string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/session", nil)
	req.AddCookie(c)
	req.RemoteAddr = remote
	req.Header.Set("User-Agent", ua)
	return servePolicy(rt, req)
}

func TestSessionBindingModes(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	loginTestSession(t, rt, db)
	ctx := context.Background()
	set := func(mode string) {
		t.Helper()
		if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeySessionsBinding, json.RawMessage(`"`+mode+`"`), "test"); err != nil {
			t.Fatalf("set %s: %v", mode, err)
		}
	}
	c := bindingSignIn(t, rt, "203.0.113.10:5000", bindChrome126)

	// Off never blocks, even for a new network and browser.
	if rec := bindingGet(rt, c, "198.51.100.9:1", bindFirefox); rec.Code != http.StatusOK {
		t.Fatalf("off blocked: %d", rec.Code)
	}

	set("warn")
	if rec := bindingGet(rt, c, "198.51.100.9:1", bindChrome126); rec.Code != http.StatusOK {
		t.Fatalf("warn blocked: %d", rec.Code)
	}
	bindingGet(rt, c, "198.51.100.9:1", bindChrome126)
	lreq := sessPolicyReq(t, c, http.MethodGet, "/api/v1/security/sessions", "", "198.51.100.9:1")
	lreq.Header.Set("User-Agent", bindChrome126)
	list := servePolicy(rt, lreq)
	if !strings.Contains(list.Body.String(), `"mismatch":"network_changed"`) || !strings.Contains(list.Body.String(), `"network":"203.0.113.0/24"`) {
		t.Fatalf("list lacks coarse mismatch: %s", list.Body)
	}
	entries, err := db.ListAuditEntries(ctx, 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	events := 0
	for _, e := range entries {
		if e.Action == accountEventSessionBinding {
			events++
		}
	}
	if events != 1 {
		t.Fatalf("warn recorded %d events for one change, want 1", events)
	}

	set("require")
	// Same /24 and a minor browser update stay allowed.
	if rec := bindingGet(rt, c, "203.0.113.200:1", bindChrome127); rec.Code != http.StatusOK {
		t.Fatalf("same /24 blocked: %d %s", rec.Code, rec.Body)
	}
	// Another browser family on the same network is a change.
	c2 := bindingSignIn(t, rt, "203.0.113.10:5000", bindChrome126)
	if rec := bindingGet(rt, c2, "203.0.113.10:1", bindFirefox); rec.Code != http.StatusUnauthorized || policyCode(rec) != "session_rebind_required" {
		t.Fatalf("browser change: %d %s", rec.Code, rec.Body)
	}
	// A changed /24 ends the session.
	c3 := bindingSignIn(t, rt, "203.0.113.10:5000", bindChrome126)
	rec := bindingGet(rt, c3, "198.51.100.9:1", bindChrome126)
	if rec.Code != http.StatusUnauthorized || policyCode(rec) != "session_rebind_required" {
		t.Fatalf("network change: %d %s", rec.Code, rec.Body)
	}
	if rec := bindingGet(rt, c3, "203.0.113.10:1", bindChrome126); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked session still works: %d", rec.Code)
	}
}
