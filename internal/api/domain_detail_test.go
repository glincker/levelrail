package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func domainJSONHandler(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}
}

func domainDetailFakes(t *testing.T, zones bool) {
	t.Helper()
	z := `{"zones":[]}`
	if zones {
		z = `{"zones":[{"id":"z1","name":"example.com","status":"active","plan":"Free","nameservers":["a.ns"]}]}`
	}
	domainDetailHandlers = map[string]http.HandlerFunc{
		"zones":     domainJSONHandler(z),
		"dns":       domainJSONHandler(`{"items":[{"id":"r1","type":"A","name":"app.example.com","content":"203.0.113.9","ttl":1,"proxied":false,"managed_by":null}]}`),
		"certs":     domainJSONHandler(`{"zones":[{"zone_id":"z1","zone":"example.com","edge":[{"id":"e1","type":"universal","hosts":["*.example.com"],"status":"active","authority":"Google","expires_at":"2099-01-01T00:00:00Z"}],"origin":[]}]}`),
		"security":  domainJSONHandler(`{"ssl":"full","always_https":false,"min_tls":"1.2","hsts":{}}`),
		"analytics": domainJSONHandler(`{"series":[{"t":"x","requests":5}],"totals":{"requests":10,"cached_requests":5,"status_5xx":1}}`),
		"tunnels":   domainJSONHandler(`{"tunnels":[]}`),
	}
	prev := domainHealthProbe
	domainHealthProbe = func(context.Context, string, time.Duration) domainHealthEntry {
		return domainHealthEntry{checkedAt: time.Now().UTC(), dns: true, https: true, reachable: true, latencyMS: 12}
	}
	t.Cleanup(func() {
		domainDetailHandlers = nil
		domainHealthProbe = prev
		domainHealthCache = hubReadCache[domainHealthEntry]{}
	})
}

func domainDetailGet(t *testing.T, rt *Router, cookie *http.Cookie, host string) (int, map[string]any) {
	t.Helper()
	var code int
	var body map[string]any
	for i := 0; i < 150; i++ {
		rec := hubGet(t, rt, cookie, "/api/v1/domains/"+host, nil)
		code, body = rec.Code, nil
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if m, ok := body["meta"].(map[string]any); code != http.StatusOK || (ok && m["pending"] == false && body["health"] != nil) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	return code, body
}

func TestDomainDetailAppWithoutCloudflare(t *testing.T) {
	domainDetailFakes(t, false)
	rt, cookie := hubLayerFixture(t)
	rt.domains = stubServiceDomains{{Domain: "app.example.org", ServiceName: "web"}}
	code, body := domainDetailGet(t, rt, cookie, "app.example.org")
	if code != http.StatusOK || body["source"] != "levelrail" || body["app"] == nil {
		t.Fatalf("detail = %d %v", code, body)
	}
	for _, k := range []string{"cloudflare", "security", "analytics", "tunnel"} {
		if v, ok := body[k]; !ok || v != nil {
			t.Fatalf("%s should be present and null, got %v (%v)", k, v, ok)
		}
	}
}

func TestDomainDetailAppOnlyDNSAndActivity(t *testing.T) {
	domainDetailFakes(t, false)
	rt, cookie := hubLayerFixture(t)
	domainHealthProbe = func(context.Context, string, time.Duration) domainHealthEntry {
		return domainHealthEntry{checkedAt: time.Now().UTC(), dns: true, https: true, reachable: true, addrs: []string{"203.0.113.9"}}
	}
	rt.domains = stubServiceDomains{{Domain: "app.example.org", ServiceName: "web"}}
	ctx := context.Background()
	if err := rt.deployAttempts.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "da1", ServiceName: "web", Image: "img:v1", Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, store.AuditEntry{ID: "au1", ActorType: "session", ActorName: "owner", Method: "POST", Path: "/api/v1/domains/app.example.org", StatusCode: 200, Action: "domain.attached", CreatedAt: store.FormatAuditTime(time.Now())}); err != nil {
		t.Fatal(err)
	}
	_, body := domainDetailGet(t, rt, cookie, "app.example.org")
	dns, _ := body["dns"].(map[string]any)
	recs, _ := dns["records"].([]any)
	if len(recs) != 1 || recs[0].(map[string]any)["source"] != "resolver" || recs[0].(map[string]any)["content"] != "203.0.113.9" {
		t.Fatalf("dns = %v", body["dns"])
	}
	act, _ := body["activity"].([]any)
	if len(act) != 2 {
		t.Fatalf("activity = %v", body["activity"])
	}
	req := authedRequest(t, cookie, http.MethodGet, "/api/v1/domains/app.example.org", "")
	hidden := domainViewer{canApp: func(string) bool { return false }, cf: func(string) (func(string) bool, error) { return func(string) bool { return true }, nil }}
	if _, _, ok, err := rt.assembleDomainDetail(req, "app.example.org", hidden); err != nil || ok {
		t.Fatalf("caller without app read saw the domain: ok=%v err=%v", ok, err)
	}
}

func TestDomainDetailCloudflareZoneHostname(t *testing.T) {
	domainDetailFakes(t, true)
	rt, cookie := hubLayerFixture(t)
	rt.domains = stubServiceDomains{{Domain: "app.example.com", ServiceName: "web"}}
	code, body := domainDetailGet(t, rt, cookie, "app.example.com")
	if code != http.StatusOK || body["source"] != "both" {
		t.Fatalf("detail = %d %v", code, body)
	}
	for _, k := range []string{"cloudflare", "dns", "certificate", "security", "analytics"} {
		if body[k] == nil {
			t.Fatalf("%s empty in %v", k, body)
		}
	}
	checks, _ := json.Marshal(body["checks"])
	if !strings.Contains(string(checks), "dns_not_proxied") || !strings.Contains(string(checks), "no_always_https") {
		t.Fatalf("checks = %s", checks)
	}
}

func TestDomainDetailSectionsFollowGrants(t *testing.T) {
	domainDetailFakes(t, true)
	rt, _, _ := hubDBFixture(t)
	rt.domains = stubServiceDomains{{Domain: "app.example.com", ServiceName: "web"}, {Domain: "other.example.net", ServiceName: "hidden"}}
	deny := func(string) (func(string) bool, error) { return func(string) bool { return false }, nil }
	appOnly := domainViewer{canApp: func(a string) bool { return a == "web" }, cf: deny}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/domains/app.example.com", nil)
	body, _, ok, err := rt.assembleDomainDetail(req, "app.example.com", appOnly)
	if err != nil || !ok || body["app"] == nil {
		t.Fatalf("app only = %v %v %v", body, ok, err)
	}
	for _, k := range []string{"cloudflare", "security", "analytics", "tunnel"} {
		if _, has := body[k]; has {
			t.Fatalf("%s must be omitted without cloudflare.view", k)
		}
	}
	if d, _ := body["dns"].(map[string]any); d == nil {
		t.Fatal("local dns section must be present without cloudflare.view")
	}
	if _, _, ok, _ = rt.assembleDomainDetail(req, "other.example.net", appOnly); ok {
		t.Fatal("a hidden app domain must not resolve")
	}
	none := domainViewer{canApp: func(string) bool { return false }, cf: deny}
	if _, _, ok, _ = rt.assembleDomainDetail(req, "app.example.com", none); ok {
		t.Fatal("a caller who sees nothing must get not found")
	}
	var _ store.ServiceDomain
}
