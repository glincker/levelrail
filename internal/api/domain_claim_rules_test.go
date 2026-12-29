package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func setClaimPrimaryDomain(t *testing.T, db *store.DB, domain string) {
	t.Helper()
	res, err := db.ExecContext(context.Background(), `UPDATE ingress_settings SET primary_domain = ?`, domain)
	if n, _ := res.RowsAffected(); err != nil || n == 0 {
		t.Fatalf("set primary domain: %v (%d rows)", err, n)
	}
}

func composeWithDomain(domain string) string {
	return "x-levelrail-domains:\n  web: \"" + domain + "\"\nservices:\n  web:\n    image: nginx:1.27\n"
}

func TestComposeDeployDomainRules(t *testing.T) {
	cases := []struct {
		name     string
		domain   string
		root     bool
		wantCode int
		wantBody string
	}{
		{"primary domain refused", "lr.example.com", true, http.StatusConflict, "primary domain"},
		{"non-root wildcard refused", "*.shop.example.com", false, http.StatusForbidden, wildcardNeedsRoot},
		{"plain domain allowed", "shop.example.com", false, http.StatusOK, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			setClaimPrimaryDomain(t, db, "lr.example.com")
			abilities := []string{AbilityWrite, AbilityDeploy}
			if c.root {
				abilities = []string{AbilityRoot}
			}
			plain := "lr_test_" + strings.ReplaceAll(c.name, " ", "_")
			if err := db.SaveAPIToken(context.Background(), store.APIToken{
				ID: "tok", Name: "deployer", TokenHash: hashToken(plain), Abilities: abilities, CreatedAt: time.Now(),
			}); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/shop/compose", strings.NewReader(composeWithDomain(c.domain)))
			req.Header.Set("Authorization", "Bearer "+plain)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, req)
			ok := rec.Code == c.wantCode || c.wantCode == http.StatusOK && rec.Code < 300
			if !ok || !strings.Contains(rec.Body.String(), c.wantBody) {
				t.Fatalf("status = %d, want %d with %q; body = %s", rec.Code, c.wantCode, c.wantBody, rec.Body.String())
			}
		})
	}
}

func TestEnvironmentCloneRefusesPlatformDomain(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedCloneFixture(t, db)
	setClaimPrimaryDomain(t, db, "web-staging.eu.example.com")

	body := `{"new_environment_name":"eu","copy_domains":true,"domain_rewrite":{"find":"example.com","replace":"eu.example.com"}}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/environments/env_src/clone", body))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "primary domain") {
		t.Fatalf("status = %d, want 409 naming the primary domain; body = %s", rec.Code, rec.Body.String())
	}
}

func TestComposeDeployRefusesPlatformHosts(t *testing.T) {
	cases := []struct {
		name string
		set  func(t *testing.T, db *store.DB)
		host string
	}{
		{"registry host", func(t *testing.T, db *store.DB) {
			if err := db.UpdateRegistrySettings(context.Background(), store.RegistrySettings{Enabled: true, Host: "reg.example.com"}); err != nil {
				t.Fatal(err)
			}
		}, "reg.example.com"},
		{"status page host", func(t *testing.T, db *store.DB) {
			if err := db.SaveStatusPageSettings(context.Background(), store.StatusPageSettings{Enabled: true, Title: "s", CustomDomain: "status.example.com"}); err != nil {
				t.Fatal(err)
			}
		}, "status.example.com"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			rt.statusPage = db // the test router leaves the status page off
			c.set(t, db)
			plain := "lr_test_platform_" + strings.ReplaceAll(c.name, " ", "_")
			if err := db.SaveAPIToken(context.Background(), store.APIToken{
				ID: "tok", Name: "deployer", TokenHash: hashToken(plain), Abilities: []string{AbilityRoot}, CreatedAt: time.Now(),
			}); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/shop/compose", strings.NewReader(composeWithDomain(c.host)))
			req.Header.Set("Authorization", "Bearer "+plain)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusConflict {
				t.Fatalf("status = %d, want 409; body = %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestCanonicalSubmittedDomains(t *testing.T) {
	got := canonicalSubmittedDomains([]string{"Shop.Example.com.", "old.example.com", "Keep.example.com"},
		[]string{"Old.example.com", "Keep.example.com"})
	want := []string{"shop.example.com", "Old.example.com", "Keep.example.com"}
	if !slices.Equal(got, want) {
		t.Fatalf("domains = %v, want %v", got, want)
	}
}
