package api

import (
	"net/http"
	"testing"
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
