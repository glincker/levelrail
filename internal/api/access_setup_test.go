package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAccessSuggestionDetectsRealHosts(t *testing.T) {
	t.Parallel()
	s := suggestAccess(accessFacts{
		requestHost: "lr.demohost.dev", viaTunnel: true, httpsOK: true, requestHostServed: true,
		primary: "203.0.113.7.sslip.io",
		appDomains: []store.ServiceDomain{
			{ServiceName: "one", Domain: "one.lab.demohost.dev"},
			{ServiceName: "two", Domain: "two.lab.demohost.dev"},
			{ServiceName: "ip", Domain: "ip.203.0.113.7.sslip.io"},
		},
	})
	got := map[string]string{}
	for _, c := range s.Changes {
		got[c.Field] = c.To
	}
	want := map[string]string{
		accessFieldDashboardURL: "https://lr.demohost.dev",
		accessFieldPrimary:      "lr.demohost.dev",
		accessFieldAppsBase:     "lab.demohost.dev",
	}
	for field, to := range want {
		if got[field] != to {
			t.Errorf("%s = %q, want %q", field, got[field], to)
		}
	}

	for _, host := range []string{"203.0.113.7", "localhost", "203.0.113.7.sslip.io"} {
		if s := suggestAccess(accessFacts{requestHost: host, httpsOK: true, requestHostServed: true}); len(s.Changes) != 0 {
			t.Errorf("host %q produced changes %+v", host, s.Changes)
		}
	}
}

func TestAccessApplyRequiresRootAndConfirm(t *testing.T) {
	t.Parallel()
	rt, db := newFixitRouter(t)
	cookie := loginTestSession(t, rt, db)
	code, reader := mintToken(t, rt, cookie, `{"name":"access-reader"}`)
	if code != http.StatusCreated {
		t.Fatalf("mint read token = %d", code)
	}
	body := `{"confirm":true,"primary_domain":"lr.demohost.dev"}`

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, guideTokenRequest(http.MethodPost, "/api/v1/setup/access/apply", body, reader.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("read token apply = %d, want 403: %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/setup/access/apply", `{"primary_domain":"lr.demohost.dev"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unconfirmed apply = %d, want 400", rec.Code)
	}
	if s, err := db.GetIngressSettings(context.Background()); err != nil || s.PrimaryDomain != "" {
		t.Fatalf("primary domain changed by a refused apply: %q %v", s.PrimaryDomain, err)
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/setup/access/apply", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("root apply = %d: %s", rec.Code, rec.Body.String())
	}
	if s, err := db.GetIngressSettings(context.Background()); err != nil || s.PrimaryDomain != "lr.demohost.dev" {
		t.Fatalf("primary domain = %q %v", s.PrimaryDomain, err)
	}
}
