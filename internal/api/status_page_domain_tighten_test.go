package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestStatusDomain_ChangeNeedsRootAndPublishChecksWildcard(t *testing.T) {
	rt, db, cookie := newStatusRouter(t, 100)
	const plaintext = "status-write-token" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(t.Context(), store.APIToken{
		ID: "tok_status_write", Name: "writer", TokenHash: hashToken(plaintext), Abilities: []string{AbilityWrite}, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/status-page", `{"enabled":false,"custom_domain":"status.acme.dev"}`); rec.Code != http.StatusOK {
		t.Fatalf("root set = %d, body = %s", rec.Code, rec.Body.String())
	}
	put := func(body string) int { return gateDo(rt, http.MethodPut, "/api/v1/status-page", plaintext, body).Code }
	for _, domain := range []string{"other.acme.dev", ""} {
		if code := put(`{"enabled":false,"custom_domain":"` + domain + `"}`); code != http.StatusForbidden {
			t.Errorf("write token domain %q = %d, want 403", domain, code)
		}
	}
	if code := put(`{"title":"Acme","custom_domain":"status.acme.dev"}`); code != http.StatusOK {
		t.Errorf("write token other edit = %d, want 200", code)
	}
	seedAppWithDomains(t, db, "*.acme.dev")
	if code := put(`{"enabled":true,"custom_domain":"status.acme.dev"}`); code != http.StatusConflict {
		t.Errorf("publish under a wildcard = %d, want 409", code)
	}
}

type failingStatusDB struct{ StatusPageStore }

func (failingStatusDB) GetStatusPageSettings(context.Context) (store.StatusPageSettings, error) {
	return store.StatusPageSettings{}, errors.New("database is locked")
}

func TestStatusHostHandler_UnreadableSettings(t *testing.T) {
	rt, db, _ := newStatusRouter(t, 100)
	rt.publicHost = "panel.example.net"
	working := rt.statusPage
	rt.statusPage = failingStatusDB{working}
	reached := false
	h := rt.StatusHostHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	do := func(host string) (int, bool) {
		reached = false
		req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, reached
	}
	if code, hit := do("status.acme.dev"); code != http.StatusServiceUnavailable || hit {
		t.Errorf("unknown host = %d, reached = %v, want 503", code, hit)
	}
	for _, host := range []string{"Panel.Example.NET.:443", "127.0.0.1:8080", "[::1]:8080", "localhost"} {
		if _, hit := do(host); !hit {
			t.Errorf("dashboard host %q was blocked", host)
		}
	}
	s, err := db.GetStatusPageSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.CustomDomain = "xn--bcher-kva.acme.dev"
	if err := db.SaveStatusPageSettings(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	rt.statusPage = working
	// The failure was not cached, and a Unicode or dotted spelling stays locked.
	if code, hit := do("B\u00fccher.acme.dev..:443"); code != http.StatusNotFound || hit {
		t.Errorf("status host after recovery = %d, reached = %v, want 404", code, hit)
	}
}

func TestStatusPageDomain_RefreshLimitAndRenewRefusal(t *testing.T) {
	rt, db, cookie := newStatusRouter(t, 1)
	rt.detectPublicIPs = func(context.Context) []string { return nil }
	rt.lookupHost = func(context.Context, string) ([]string, error) { return nil, errors.New("no such host") }
	if rec := putStatusDomain(t, rt, cookie, "status.acme.dev"); rec.Code != http.StatusOK {
		t.Fatalf("set domain = %d, body = %s", rec.Code, rec.Body.String())
	}
	for _, want := range []int{http.StatusOK, http.StatusTooManyRequests} {
		if rec := apiDo(t, rt, cookie, http.MethodGet, "/api/v1/status-page/domain?refresh=true", ""); rec.Code != want {
			t.Errorf("refresh = %d, want %d, body = %s", rec.Code, want, rec.Body.String())
		}
	}
	now := time.Now()
	for i := range 5 {
		rt.certLedger.RecordFailure("status.acme.dev", now.Add(-time.Duration(i)*time.Minute), now)
	}
	if rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/status-page/domain/cert/renew", ""); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("renew = %d, want 429, body = %s", rec.Code, rec.Body.String())
	}
	var n int
	if err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = ? AND status_code = 429`, auditActionCertRenew).Scan(&n); err != nil || n != 1 {
		t.Errorf("audit rows = %d, %v, want 1", n, err)
	}
}
