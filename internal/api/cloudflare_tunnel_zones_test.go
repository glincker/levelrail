package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/store"
)

const (
	tunnelZoneCom = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	tunnelZoneOrg = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// twoZoneTunnels adds a second zone (z2, example.org) to the one-zone tunnel fake.
func twoZoneTunnels(fake *fakeCFTunnels) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Grant scopes need 32 hex zone ids, the shared fake only knows z1.
		r.URL.Path = strings.Replace(r.URL.Path, "/zones/"+tunnelZoneCom, "/zones/z1", 1)
		r.URL.Path = strings.Replace(r.URL.Path, "/zones/"+tunnelZoneOrg, "/zones/z2", 1)
		switch {
		case r.URL.Path == "/zones":
			_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"` + tunnelZoneCom + `","name":"example.com"},{"id":"` + tunnelZoneOrg + `","name":"example.org"}],"result_info":{"page":1,"total_pages":1}}`))
		case r.URL.Path == "/zones/z2/dns_records" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"success":true,"result":[],"result_info":{"page":1,"total_pages":1}}`))
		case r.URL.Path == "/zones/z2/dns_records":
			_, _ = w.Write([]byte(`{"success":true,"result":{"id":"n2"}}`))
		default:
			fake.ServeHTTP(w, r)
		}
	})
}

// Through the HTTP route: auto_cname across two zones needs dns.write on both, and a repoint needs step-up.
func TestCloudflareTunnelHostnamesAcrossZones(t *testing.T) {
	fake := &fakeCFTunnels{tunnels: map[string]map[string]any{}, conns: map[string]int{}, ingress: map[string][]map[string]any{},
		recs: []map[string]any{cfRec("r-old", "CNAME", "a.example.com", "old.cfargotunnel.com", 1, cloudflarehub.ManagedMarker)}}
	srv := httptest.NewServer(twoZoneTunnels(fake))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })

	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	admin := loginTestSession(t, rt, db)
	ctx := context.Background()
	if rec := doPolicy(t, rt, admin, http.MethodPost, "/api/v1/cloudflare/tunnels", `{"name":"edge"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create tunnel = %d %s", rec.Code, rec.Body)
	}
	if err := db.CreateUser(ctx, store.User{ID: "member", Email: "member@x.test", DisplayName: "member", Abilities: []string{"read", "write:sensitive"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	grant := func(id, scope string, actions ...string) {
		t.Helper()
		if err := db.CreateCloudflareGrant(ctx, store.CloudflareGrant{ID: id, OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: scope,
			Actions: actions, CreatedBy: "seed", CreatedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	member := sessionCookieForTest(t, rt, "member")
	const path = "/api/v1/cloudflare/tunnels/t-new/hostnames"
	const body = `{"hostnames":[{"hostname":"b.example.com","service":"http://localhost:1"},{"hostname":"c.example.org","service":"http://localhost:1"}],"dry_run":true}`
	grant("cfg_t_acct", "account", store.CloudflareActionTunnelsWrite, store.CloudflareActionView)
	grant("cfg_t_z1", "zone:"+tunnelZoneCom, store.CloudflareActionDNSWrite)

	rec := doPolicy(t, rt, member, http.MethodPut, path, body)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "missing_grant") || !strings.Contains(rec.Body.String(), store.CloudflareActionDNSWrite) {
		t.Fatalf("dns.write on one zone = %d %s", rec.Code, rec.Body)
	}
	grant("cfg_t_z2", "zone:"+tunnelZoneOrg, store.CloudflareActionDNSWrite)
	if rec = doPolicy(t, rt, member, http.MethodPut, path, body); rec.Code != http.StatusOK {
		t.Fatalf("dns.write on both zones = %d %s", rec.Code, rec.Body)
	}

	// Rewriting the managed CNAME a.example.com to this tunnel repoints an existing record.
	repoint := `{"hostnames":[{"hostname":"a.example.com","service":"http://localhost:1"}],"dry_run":true}`
	var dry cloudflareTunnelHostnamesDryRun
	rec = doPolicy(t, rt, member, http.MethodPut, path, repoint)
	if err := json.Unmarshal(rec.Body.Bytes(), &dry); err != nil || rec.Code != http.StatusOK || !dry.Critical || dry.StepUp == nil || !dry.StepUp.Required {
		t.Fatalf("repoint dry run = %d %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, member, http.MethodPut, path, strings.Replace(repoint, `,"dry_run":true`, "", 1))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "step_up_required") {
		t.Fatalf("repoint apply without step-up = %d %s", rec.Code, rec.Body)
	}
}
