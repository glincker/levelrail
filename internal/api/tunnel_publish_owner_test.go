package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/standalone"
	"github.com/glincker/levelrail/internal/store"
)

func TestPublishServesSitesAndProxiedDomainsWithoutSkippingGates(t *testing.T) {
	fake := &fakeCFTunnels{tunnels: map[string]map[string]any{}, conns: map[string]int{}, ingress: map[string][]map[string]any{}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })

	rt, db := newFixitRouter(t)
	rt.cloudflareHub = protectHubFake{}
	rt.cloudflareTunnelSecrets = newFakeCloudflareTunnelSecrets()
	rt.standaloneSafety = StandaloneSafety{ControlPorts: []standalone.ControlPort{{Port: 8080, Label: "dashboard and API"}}}
	rt.detectPublicIPs = func(context.Context) []string { return nil }
	cookie := loginTestSession(t, rt, db)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1", Domains: []string{"app.example.com"}}))
	must(db.SaveStaticSite(ctx, store.StaticSite{Name: "docs", Domains: []string{"docs.example.com"}, RootDir: t.TempDir()}))
	for host, target := range map[string]string{
		"nas.example.com": "127.0.0.1:3000", "panel.example.com": "127.0.0.1:8080", "gated.example.com": "app:web",
	} {
		must(db.CreateStandaloneDomain(ctx, store.StandaloneDomain{Domain: host, Target: target, WebSocket: true}))
	}
	must(db.SetAppLoginGate(ctx, store.AppLoginGate{App: "web", Enabled: true, Allow: store.LoginGateAllowAdmins}))

	plan := func(id, host string) *httptest.ResponseRecorder {
		t.Helper()
		body := `{"app_id":"` + id + `","hostname":"` + host + `","dry_run":true}`
		rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/domains/publish", body)
		// The zone list loads in the background on first use.
		for deadline := time.Now().Add(5 * time.Second); rec.Code == http.StatusBadRequest && time.Now().Before(deadline); {
			time.Sleep(20 * time.Millisecond)
			rec = doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/domains/publish", body)
		}
		return rec
	}
	for _, tc := range []struct{ id, host, want string }{
		{"docs", "docs.example.com", `{"id":"app_domain","action":"keep","detail":"docs.example.com"}`},
		{standalone.Scope, "nas.example.com", `{"id":"app_domain","action":"keep","detail":"nas.example.com"}`},
		{standalone.Scope, "panel.example.com", "target_refused"},
		{standalone.Scope, "gated.example.com", "target_refused"},
		{standalone.Scope, "new.example.com", "domain_not_found"},
		{"docs", "new.example.com", "domain_not_found"},
		{"web", "docs.example.com", "domain_in_use"},
		{"web", "nas.example.com", "domain_in_use"},
		{standalone.Scope, "app.example.com", "domain_in_use"},
		{"missing", "docs.example.com", "app_not_found"},
	} {
		if rec := plan(tc.id, tc.host); !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s %s = %d %s, want %s", tc.id, tc.host, rec.Code, rec.Body, tc.want)
		}
	}

	if rec := plan(standalone.Scope, "nas.example.com"); !strings.Contains(rec.Body.String(), `"target":"127.0.0.1:3000"`) {
		t.Errorf("the plan does not show the target: %s", rec.Body)
	}

	hash := func() string {
		var out tunnelPublishResponse
		must(json.Unmarshal(plan(standalone.Scope, "nas.example.com").Body.Bytes(), &out))
		return out.PlanHash
	}
	before := hash()
	must(db.UpdateStandaloneDomain(ctx, store.StandaloneDomain{Domain: "nas.example.com", Target: "127.0.0.1:3001", WebSocket: true}))
	if after := hash(); before == "" || before == after {
		t.Error("a retargeted proxied domain must change the plan hash")
	}

	must(db.SetDomainAuthGate(ctx, store.DomainAuthGate{Domain: "gated.example.com", Enabled: true, Provider: "builtin"}))
	if rec := plan(standalone.Scope, "gated.example.com"); rec.Code != http.StatusOK {
		t.Errorf("a gated domain in front of a gated app = %d %s", rec.Code, rec.Body)
	}
}

func TestPublishedProxiedDomainCannotMoveToControlPort(t *testing.T) {
	rt, db := newFixitRouter(t)
	rt.standaloneSafety = StandaloneSafety{ControlPorts: []standalone.ControlPort{{Port: 8080, Label: "dashboard and API"}}}
	rt.detectPublicIPs = func(context.Context) []string { return []string{"192.168.1.50"} }
	cookie := loginTestSession(t, rt, db)
	for _, host := range []string{"nas.example.com", "local.example.com"} {
		if err := db.CreateStandaloneDomain(t.Context(), store.StandaloneDomain{Domain: host, Target: "127.0.0.1:3000", WebSocket: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetFixitSetting(t.Context(), store.TunnelPublishedSettingKey,
		`[{"hostname":"nas.example.com","app_id":"_standalone"}]`, "u", time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		host, target string
		want         int
	}{
		{"nas.example.com", "8080", http.StatusConflict},
		{"nas.example.com", "192.168.1.50:8080", http.StatusConflict},
		{"nas.example.com", "192.168.1.50:3001", http.StatusOK},
		{"local.example.com", "192.168.1.50:8080", http.StatusOK},
	} {
		rec := doPolicy(t, rt, cookie, http.MethodPut, "/api/v1/domains/standalone/"+tc.host, `{"target":"`+tc.target+`","confirm":true}`)
		if rec.Code != tc.want {
			t.Errorf("%s to %s = %d %s, want %d", tc.host, tc.target, rec.Code, rec.Body, tc.want)
		}
	}
}

func TestUnpublishNeedsWriteOnCurrentHolder(t *testing.T) {
	rt, db := newFixitRouter(t)
	bootstrapTestAdmin(t, db)
	ctx := t.Context()
	token := seedMatrixToken(t, db, "tok_write", []string{AbilityWrite})
	unpublish := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/domains/unpublish", strings.NewReader(`{"app_id":"web","hostname":"moved.example.com","dry_run":true}`))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetFixitSetting(ctx, store.TunnelPublishedSettingKey, `[{"hostname":"moved.example.com","app_id":"web"}]`, "u", time.Now()); err != nil {
		t.Fatal(err)
	}
	if rec := unpublish(); rec.Code != http.StatusOK {
		t.Fatalf("unpublish a hostname no one serves = %d %s", rec.Code, rec.Body)
	}
	// A proxied domain needs write:sensitive, which this token does not have.
	if err := db.CreateStandaloneDomain(ctx, store.StandaloneDomain{Domain: "moved.example.com", Target: "127.0.0.1:3000"}); err != nil {
		t.Fatal(err)
	}
	if rec := unpublish(); rec.Code != http.StatusForbidden {
		t.Errorf("unpublish a hostname a proxied domain serves = %d %s", rec.Code, rec.Body)
	}
}

func TestPublishProxiedDomainClosedToTenants(t *testing.T) {
	f := newTeamFixture(t)
	for _, role := range allTeamRoles {
		for path, body := range map[string]string{
			"/api/v1/domains/publish":   `{"app_id":"_standalone","hostname":"nas.example.com","dry_run":true}`,
			"/api/v1/domains/unpublish": `{"app_id":"_standalone","hostname":"nas.example.com","dry_run":true}`,
		} {
			if rec := doPolicy(t, f.rt, f.cookies[role], http.MethodPost, path, body); rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
				t.Errorf("%s %s = %d %s", role, path, rec.Code, rec.Body)
			}
		}
	}
}

func TestPublishProxiedDomainNeedsWriteSensitive(t *testing.T) {
	rt, db := newFixitRouter(t)
	bootstrapTestAdmin(t, db)
	for ability, want := range map[string]int{AbilityWrite: http.StatusForbidden, AbilityWriteSensitive: http.StatusOK} {
		token := seedMatrixToken(t, db, "tok_"+strings.ReplaceAll(ability, ":", "_"), []string{AbilityWrite, ability})
		for _, c := range []struct{ method, path, body string }{
			{http.MethodPost, "/api/v1/domains/publish", `{"app_id":"_standalone","dry_run":true}`},
			{http.MethodGet, "/api/v1/domains/published?app_id=_standalone", ""},
		} {
			req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, req)
			if rec.Code != want {
				t.Errorf("%s %s with %s = %d %s, want %d", c.method, c.path, ability, rec.Code, rec.Body, want)
			}
		}
	}
}
