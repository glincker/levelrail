package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func putStatusDomain(t *testing.T, rt *Router, cookie *http.Cookie, domain string) *httptest.ResponseRecorder {
	t.Helper()
	return apiDo(t, rt, cookie, http.MethodPut, "/api/v1/status-page", `{"enabled":true,"custom_domain":"`+domain+`"}`)
}

func TestStatusDomain_RefusesHostsAlreadyInUse(t *testing.T) {
	rt, db, cookie := newStatusRouter(t, 100)
	rt.publicHost = "panel.example.net"
	setClaimPrimaryDomain(t, db, "dash.example.com")
	if _, err := db.ExecContext(t.Context(), `UPDATE ingress_settings SET apps_base_domain = 'apps.example.com'`); err != nil {
		t.Fatal(err)
	}
	seedAppWithDomains(t, db, "xn--bcher-kva.example.com", "*.wild.example.com")

	for name, domain := range map[string]string{
		"dashboard":              "Dash.Example.COM.",
		"public host":            "panel.example.net",
		"request host":           "example.com",
		"apps base apex":         "apps.example.com",
		"app domain as punycode": "Bücher.example.com",
		"under app wildcard":     "status.wild.example.com",
	} {
		if rec := putStatusDomain(t, rt, cookie, domain); rec.Code != http.StatusConflict {
			t.Errorf("%s: PUT %q = %d, want 409, body = %s", name, domain, rec.Code, rec.Body.String())
		}
	}
	for _, domain := range []string{"*.example.org", "localhost", "10.0.0.1", "a b.example.com"} {
		if rec := putStatusDomain(t, rt, cookie, domain); rec.Code != http.StatusBadRequest {
			t.Errorf("PUT %q = %d, want 400", domain, rec.Code)
		}
	}
	rec := putStatusDomain(t, rt, cookie, "Status.Apps.Example.com.")
	if rec.Code != http.StatusOK {
		t.Fatalf("free host = %d, body = %s", rec.Code, rec.Body.String())
	}
	if s, err := db.GetStatusPageSettings(t.Context()); err != nil || s.CustomDomain != "status.apps.example.com" {
		t.Fatalf("stored domain = %q, %v", s.CustomDomain, err)
	}
	if rec := putStatusDomain(t, rt, cookie, ""); rec.Code != http.StatusOK {
		t.Errorf("clearing the domain = %d", rec.Code)
	}
}

func TestStatusDomain_CannotBeTakenByOtherRoutes(t *testing.T) {
	rt, db, cookie := newStatusRouter(t, 100)
	seedApp(t, db, "web")
	// Unpublished still holds the host.
	rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/status-page", `{"enabled":false,"custom_domain":"status.acme.dev"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("set domain = %d, body = %s", rec.Code, rec.Body.String())
	}
	for _, body := range []string{`{"add":["STATUS.acme.dev."]}`, `{"set":["status.acme.dev"]}`} {
		if rec := apiDo(t, rt, cookie, http.MethodPatch, "/api/v1/apps/web/domains", body); rec.Code != http.StatusConflict {
			t.Errorf("app domain %s = %d, want 409, body = %s", body, rec.Code, rec.Body.String())
		}
	}
	if owner, err := rt.primaryDomainOwner(t.Context(), "Status.acme.dev."); err != nil || owner != statusPageHostLabel {
		t.Errorf("primaryDomainOwner = %q, %v", owner, err)
	}
}

func TestStatusHostHandler_ServesOnlyPublicStatusPaths(t *testing.T) {
	rt, _, cookie := newStatusRouter(t, 1000)
	if rec := putStatusDomain(t, rt, cookie, "status.acme.dev"); rec.Code != http.StatusOK {
		t.Fatalf("set domain = %d, body = %s", rec.Code, rec.Body.String())
	}
	reached := false
	h := rt.StatusHostHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	do := func(host, target string) int {
		req := httptest.NewRequest(http.MethodGet, "http://placeholder"+target, nil)
		req.Host = host
		req.Header.Set("X-Forwarded-Host", "dash.acme.dev")
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	private := []string{
		"/api/v1/status-page", "/api/v1/apps", "/login", "/assets/index.js", "/public/status/../../api/v1/apps",
		"/status/incidents/../../api/v1/apps", "/status/incidents/..%2F..%2Fapi", "//api/v1/apps", "/%2e%2e/api/v1/apps",
	}
	hosts := []string{"status.acme.dev", "STATUS.ACME.DEV", "status.acme.dev.", "status.acme.dev:443", "status.acme.dev.:8443"}
	for _, host := range hosts {
		for _, target := range private {
			if code := do(host, target); code != http.StatusNotFound || reached {
				t.Errorf("host %q %q = %d, reached dashboard = %v", host, target, code, reached)
			}
			reached = false
		}
		if code := do(host, "/"); code != http.StatusOK || reached {
			t.Errorf("host %q page = %d, reached = %v", host, code, reached)
		}
	}
	do("dash.acme.dev", "/api/v1/apps")
	if !reached {
		t.Error("another host must pass through")
	}
}

func TestStatusHostHandler_NeverLocksTheDashboardHost(t *testing.T) {
	rt, db, _ := newStatusRouter(t, 100)
	setClaimPrimaryDomain(t, db, "dash.acme.dev")
	s, err := db.GetStatusPageSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.CustomDomain = "dash.acme.dev"
	if err := db.SaveStatusPageSettings(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	reached := false
	h := rt.StatusHostHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
	req.Host = "dash.acme.dev"
	h.ServeHTTP(httptest.NewRecorder(), req)
	if !reached {
		t.Error("a stored dashboard host must not lock admins out")
	}
}
