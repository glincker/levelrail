package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/store"
)

func TestPublishRetryKeepsCertificateChoiceAndWaitsForTheLock(t *testing.T) {
	fake := &fakeCFTunnels{tunnels: map[string]map[string]any{}, conns: map[string]int{}, ingress: map[string][]map[string]any{}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })

	rt, db := newFixitRouter(t)
	rt.cloudflareHub = protectHubFake{}
	rt.cloudflareTunnelSecrets = newFakeCloudflareTunnelSecrets()
	cookie := loginTestSession(t, rt, db)
	ctx := t.Context()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1", Domains: []string{"app.example.com"}}); err != nil {
		t.Fatal(err)
	}
	s, err := db.GetIngressSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.ACMEEnabled, s.ACMEEmail = true, "ops@example.com"
	if err := db.UpdateIngressSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	// What a first run saved before failing: the domain exists, its certificate is internal.
	if err := db.SetFixitSetting(ctx, store.TunnelPublishedSettingKey,
		`[{"hostname":"app.example.com","app_id":"web","internal_cert":true}]`, "u", time.Now()); err != nil {
		t.Fatal(err)
	}

	unlock := lockTunnelWrites()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/domains/publish", `{"app_id":"web","hostname":"app.example.com","dry_run":true}`)
	}()
	select {
	case rec := <-done:
		t.Fatalf("publish planned while another write held the lock: %d %s", rec.Code, rec.Body)
	case <-time.After(200 * time.Millisecond):
	}
	unlock()
	rec := <-done
	// The zone list loads in the background on first use.
	for deadline := time.Now().Add(5 * time.Second); rec.Code == http.StatusBadRequest && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
		rec = doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/domains/publish", `{"app_id":"web","hostname":"app.example.com","dry_run":true}`)
	}
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `{"id":"certificate","action":"internal"}`) {
		t.Fatalf("retry %d: %s", rec.Code, rec.Body)
	}
	var plan tunnelPublishResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || plan.PlanHash == "" {
		t.Fatalf("the dry run has no plan hash: %v %s", err, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/domains/publish",
		`{"app_id":"web","hostname":"app.example.com","overwrite":true}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "plan_hash_required") {
		t.Errorf("apply without a plan hash: %d %s", rec.Code, rec.Body)
	}
	for hash, refused := range map[string]bool{"stale": true, plan.PlanHash: false} {
		rec = doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/domains/publish",
			`{"app_id":"web","hostname":"app.example.com","overwrite":true,"plan_hash":"`+hash+`"}`)
		if got := strings.Contains(rec.Body.String(), "plan_changed"); got != refused {
			t.Errorf("hash %s: refused = %v, want %v: %d %s", hash, got, refused, rec.Code, rec.Body)
		}
	}
	a := publishPlan{out: tunnelPublishResponse{Changes: []dashboardTunnelChange{{ID: changeDNS, Action: actionReplace, Detail: "A 198.51.100.1"}}}}
	b := publishPlan{out: tunnelPublishResponse{Changes: []dashboardTunnelChange{{ID: changeDNS, Action: actionReplace, Detail: "A 198.51.100.2"}}}}
	if tunnelPlanHash(a) == tunnelPlanHash(b) {
		t.Error("the plan hash must cover the replaced record")
	}
}

func TestDashboardTunnelPlanSeesPathRules(t *testing.T) {
	rt, _ := newFixitRouter(t)
	const host, svc = "dash.example.com", "http://localhost:8080"
	for name, tc := range map[string]struct {
		rules []cloudflarehub.TunnelHostname
		want  string
	}{
		"same rule only":  {[]cloudflarehub.TunnelHostname{{Hostname: host, Service: svc}}, actionKeep},
		"extra path rule": {[]cloudflarehub.TunnelHostname{{Hostname: host, Service: svc}, {Hostname: host, Path: "/api", Service: "http://localhost:1"}}, actionReplace},
		"path rule only":  {[]cloudflarehub.TunnelHostname{{Hostname: host, Path: "/api", Service: svc}}, actionReplace},
	} {
		p := dashboardTunnelPlan{resp: dashboardTunnelResponse{Hostname: host, Service: svc}, tunnel: &cloudflarehub.Tunnel{ID: "t1", Hostnames: tc.rules}}
		if err := rt.fillDashboardChanges(t.Context(), &p, "t1"); err != nil {
			t.Fatal(err)
		}
		var got string
		for _, c := range p.resp.Changes {
			if c.ID == changeRoute {
				got = c.Action
			}
		}
		needs := strings.Contains(strings.Join(p.resp.NeedsConfirm, ","), confirmRoute)
		if got != tc.want || needs != (tc.want == actionReplace) {
			t.Errorf("%s: action %q confirm %v", name, got, needs)
		}
	}
}
