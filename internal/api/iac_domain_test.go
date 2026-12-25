package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/store"
)

const iacDomainDocs = iacTestDocs + `---
version: 1
kind: Domain
metadata: {name: app.example.com}
spec:
  app: web
  redirect: {to: "https://example.org", status: 308}
  redirects: {forceHttps: true, trailingSlash: remove}
  headers:
    response: [{set: X-Frame-Options, value: DENY}]
`

func TestIaCDomainSectionsThroughRouter(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	body := iacRequestBody(t, iacDomainDocs, map[string]any{"source": "ci"})

	var applied iacApplyResponse
	if code := iacCall(t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apply", body), &applied); code != http.StatusOK {
		t.Fatalf("apply status = %d", code)
	}
	if !applied.Result.OK() {
		t.Fatalf("apply = %+v", applied.Result.Results)
	}
	row, found, err := db.GetDomainRedirect(t.Context(), "app.example.com")
	if err != nil || !found || row.StatusCode != 308 {
		t.Fatalf("redirect = %+v %v %v", row, found, err)
	}
	var plan iacPlanResponse
	if code := iacCall(t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apply/plan", body), &plan); code != http.StatusOK {
		t.Fatalf("plan status = %d", code)
	}
	if plan.Plan.Pending() {
		t.Fatalf("plan after apply = %+v", plan.Plan.Changes)
	}
}

const iacDomainEdgeDocs = iacTestDocs + `---
version: 1
kind: Domain
metadata: {name: app.example.com}
spec:
  app: web
  firewall: {mode: block, rateLimitRps: 20, rateLimitBurst: 40}
  shield: {enabled: true, ratePerMinute: 300}
  geo: {mode: deny, countries: [FR], action: block}
  limits: {maxBodyBytes: 1048576}
  tuning: {preset: api, compression: true}
  cache: {enabled: true, rules: [{match: {kind: prefix, path: /static}, ttlSeconds: 60}]}
  routes: {rules: [{match: {kind: exact, path: /old}, action: redirect, url: "https://example.org/new"}]}
  errorPages: {pages: [{statusCode: 503, body: "<p>down</p>"}]}
  noindex: true
`

func TestIaCDomainEdgeThroughRouter(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	body := iacRequestBody(t, iacDomainEdgeDocs, map[string]any{"source": "ci"})
	var applied iacApplyResponse
	if code := iacCall(t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apply", body), &applied); code != http.StatusOK || !applied.Result.OK() {
		t.Fatalf("apply = %d %+v", code, applied)
	}
	var plan iacPlanResponse
	iacCall(t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apply/plan", body), &plan)
	if plan.Plan.Pending() {
		t.Fatalf("plan after apply = %+v", plan.Plan.Changes)
	}
	code, out := rawCall(t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/export?app=web&domain=App.example.com", ""))
	if code != http.StatusOK || !strings.Contains(out, "kind: Domain") || strings.Contains(out, "kind: App") || !strings.Contains(out, "errorPages") {
		t.Fatalf("domain export = %d %s", code, out)
	}
	if code, out := rawCall(t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/export?app=web&domain=other.example.com", "")); code != http.StatusNotFound {
		t.Fatalf("export of a host the app does not own = %d %s", code, out)
	}
	weaker := strings.Replace(iacDomainEdgeDocs, "mode: block, rateLimitRps", "mode: detect, rateLimitRps", 1)
	if _, out := rawCall(t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apply/plan", iacRequestBody(t, weaker, map[string]any{"source": "ci"}))); !strings.Contains(out, "allow_weaken") {
		t.Fatalf("weakening plan = %s", out)
	}
}

func TestIaCHeldHostGetsNoAutomaticDomain(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	settings, err := db.GetIngressSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	settings.AppsBaseDomain = "apps.example.net"
	if err := db.UpdateIngressSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	var applied iacApplyResponse
	if code := iacCall(t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apply", iacRequestBody(t, iacDomainEdgeDocs, map[string]any{"source": "ci"})), &applied); code != http.StatusOK || !applied.Result.OK() {
		t.Fatalf("apply = %d %+v", code, applied)
	}
	svc, err := db.GetDesiredService(t.Context(), "web")
	if err != nil || strings.Join(svc.Domains, ",") != "app.example.com" {
		t.Fatalf("domains = %+v %v", svc, err)
	}
}

func TestIaCDomainRouteNeedsWriteOnTarget(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	other := strings.NewReplacer("name: web", "name: billing", "app.example.com", "billing.example.com").Replace(iacTestDocs)
	for _, docs := range []string{iacTestDocs, other} {
		var applied iacApplyResponse
		if code := iacCall(t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apply", iacRequestBody(t, docs, map[string]any{"source": "seed"})), &applied); code != http.StatusOK || !applied.Result.OK() {
			t.Fatalf("seed = %d %+v", code, applied)
		}
	}
	token := seedApproverToken(t, db, "deployer", []string{AbilityRead, AbilityWrite, AbilityDeploy})
	if err := db.SavePolicy(t.Context(), store.Policy{ID: "pol_deny", Name: "deny", Document: `{"Statement":[{"Effect":"Deny","Action":["deploy"],"Resource":["app:billing"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(t.Context(), "att_deny", "pol_deny", store.PrincipalTypeToken, "deployer"); err != nil {
		t.Fatal(err)
	}
	doc := "version: 1\nkind: Domain\nmetadata: {name: app.example.com}\nspec:\n  app: web\n  routes: {rules: [{match: {kind: prefix, path: /b}, action: app, app: billing}]}\n"
	body := iacRequestBody(t, doc, map[string]any{"source": "ci"})
	if _, out := rawCall(t, rt, bearerRequest(http.MethodPost, "/api/v1/apply/plan", body, token)); !strings.Contains(out, "may not change route target") {
		t.Fatalf("plan with a denied target = %s", out)
	}
	if _, out := rawCall(t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apply/plan", body)); strings.Contains(out, "may not change route target") || strings.Contains(out, "same project") {
		t.Fatalf("root plan = %s", out)
	}
	stolen := strings.Replace(doc, "name: app.example.com", "name: billing.example.com", 1)
	code, out := rawCall(t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apply", iacRequestBody(t, stolen, map[string]any{"source": "ci"})))
	svc, err := db.GetDesiredService(t.Context(), "billing")
	if err != nil || !strings.Contains(strings.Join(svc.Domains, ","), "billing.example.com") || !strings.Contains(out, `"failed"`) {
		t.Fatalf("host takeover = %d %s %v", code, out, err)
	}
}

func TestStackDomainWeakenIsAudited(t *testing.T) {
	rt, db := newTestRouter(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/stacks/base/apply", nil)
	rt.auditSettingWeakens(req, "base", 1, iac.ApplyResult{Results: []iac.ItemResult{
		{Status: iac.StatusFailed, Change: iac.Change{Kind: iac.KindDomain, Name: "app.example.com"}, Weakened: []string{"the firewall is off"}},
		{Status: iac.StatusFailed, Change: iac.Change{Kind: iac.KindDomain, Name: "kept.example.com", Reason: iac.DomainWeakenReason + ": x"}},
	}})
	entries, err := db.ListAuditEntries(t.Context(), 10, nil, store.AuditEntryFilter{Action: auditStackDomainWeaken})
	if err != nil || len(entries) != 1 || !strings.Contains(entries[0].Detail, "app.example.com") {
		t.Fatalf("audit rows = %+v %v", entries, err)
	}
}
