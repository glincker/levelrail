package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func certsFakeCloudflare(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok := func(result string) {
			_, _ = fmt.Fprintf(w, `{"success":true,"result":%s,"result_info":{"page":1,"total_pages":1}}`, result)
		}
		switch r.URL.Path {
		case "/zones/" + testZone:
			ok(`{"id":"` + testZone + `","name":"example.com"}`)
		case "/zones/" + testZone + "/dns_records":
			ok(`[{"id":"r1","type":"A","name":"www.example.com","content":"1.1.1.1","ttl":1,"proxied":true}]`)
		case "/zones/" + testZone + "/settings":
			ok(`[{"id":"ssl","value":"full"}]`)
		case "/certificates":
			ok(`[]`)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })
}

func TestCloudflareCertsInvalidZoneID(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.cloudflareHub = consoleHubFake{}
	cookie := loginTestSession(t, rt, db)
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPut, "/api/v1/cloudflare/zones/example.com/ssl-mode", `{"mode":"full","dry_run":true}`},
		{http.MethodPost, "/api/v1/cloudflare/certificates/origin", `{"zone_id":"example.com","hosts":["a.example.com"]}`},
		{http.MethodGet, "/api/v1/cloudflare/certificates?zone=example.com", ""},
	} {
		rec := doPolicy(t, rt, cookie, tc.method, tc.path, tc.body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_zone_id") {
			t.Fatalf("%s %s = %d %s", tc.method, tc.path, rec.Code, rec.Body)
		}
	}
}

func TestCloudflareCertsGrantAndDeny(t *testing.T) {
	certsFakeCloudflare(t)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = consoleHubFake{}
	bootstrapTestAdmin(t, db)
	ctx := context.Background()
	if err := db.CreateUser(ctx, store.User{ID: "member", Email: "member@x.test", DisplayName: "member", Abilities: []string{"read", "write:sensitive"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	cookie := sessionCookieForTest(t, rt, "member")
	const path = "/api/v1/cloudflare/zones/" + testZone + "/ssl-mode"
	const body = `{"mode":"strict","dry_run":true}`

	if rec := doPolicy(t, rt, cookie, http.MethodPut, path, body); rec.Code != http.StatusForbidden {
		t.Fatalf("no grant = %d %s", rec.Code, rec.Body)
	}
	if err := db.CreateCloudflareGrant(ctx, store.CloudflareGrant{ID: "cfg_certs", OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: "account",
		Actions: []string{store.CloudflareActionEdgeWrite}, CreatedBy: "seed", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPut, path, body); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "www.example.com") {
		t.Fatalf("grant = %d %s", rec.Code, rec.Body)
	}
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_certs_deny", Name: "deny", Document: `{"Statement":[{"Effect":"Deny","Action":["write:sensitive"],"Resource":["cloudflare:account"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_certs_deny", "pol_certs_deny", store.PrincipalTypeUser, "member"); err != nil {
		t.Fatal(err)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPut, path, body); rec.Code == http.StatusOK {
		t.Fatalf("deny must win over the grant, got %d %s", rec.Code, rec.Body)
	}
}

func TestCloudflareCertsOriginNotReadyAndInUse(t *testing.T) {
	certsFakeCloudflare(t)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = consoleHubFake{}
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	rec := doPolicy(t, rt, cookie, http.MethodPut, "/api/v1/cloudflare/zones/"+testZone+"/ssl-mode", `{"mode":"strict"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "origin_not_ready") {
		t.Fatalf("strict = %d %s", rec.Code, rec.Body)
	}

	exp := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)
	if err := db.CreateCloudflareOriginCert(ctx, store.CloudflareOriginCert{ID: "cfoc_test", OrgID: store.DefaultTeamID, ZoneID: testZone, Zone: "example.com", CFID: "cf1",
		Hosts: []string{"app.example.com"}, KeyType: "ecc", ExpiresAt: exp, InstallApp: "web", InstallDomain: "app.example.com", CreatedBy: "seed", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	seedAppWithDomain(t, db)
	if err := db.SetDomainTLSCert(ctx, "app.example.com", time.Now(), exp); err != nil {
		t.Fatal(err)
	}
	rec = doPolicy(t, rt, cookie, http.MethodDelete, "/api/v1/cloudflare/certificates/origin/cfoc_test", "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "cert_in_use") || strings.Contains(rec.Body.String(), "PRIVATE KEY") {
		t.Fatalf("revoke = %d %s", rec.Code, rec.Body)
	}
}

func TestCloudflareCertIssueNeedsRootOnApp(t *testing.T) {
	certsFakeCloudflare(t)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = consoleHubFake{}
	bootstrapTestAdmin(t, db)
	ctx := context.Background()
	if err := db.CreateUser(ctx, store.User{ID: "member", Email: "member@x.test", DisplayName: "member", Abilities: []string{"read", "write:sensitive"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateCloudflareGrant(ctx, store.CloudflareGrant{ID: "cfg_issue", OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: "account",
		Actions: []string{store.CloudflareActionEdgeWrite}, CreatedBy: "seed", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	seedAppWithDomain(t, db)
	body := `{"zone_id":"` + testZone + `","hosts":["app.example.com"],"validity_days":365,"install":{"app":"web","domain":"app.example.com"},"dry_run":true}`
	rec := doPolicy(t, rt, sessionCookieForTest(t, rt, "member"), http.MethodPost, "/api/v1/cloudflare/certificates/origin", body)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "domain_cert_root_required") {
		t.Fatalf("edge.write issue = %d %s", rec.Code, rec.Body)
	}
}
