package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/iac"
)

const policyIaCDocs = `version: 1
kind: App
metadata: {name: web}
spec:
  service:
    build: {type: image, image: "docker.io/acme/web:latest"}
    port: 3000
    env:
      DB_URL: hunter2-secret-value
`

func setOrgPolicy(t *testing.T, rt *Router, cookie *http.Cookie, rules string) {
	t.Helper()
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/deploy-policies/org/org", `{"rules":`+rules+`}`)); rec.Code != http.StatusOK {
		t.Fatalf("set policy = %d %s", rec.Code, rec.Body)
	}
}

func TestIaCPlanShowsPolicyViolationPerMode(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	body := iacRequestBody(t, policyIaCDocs, nil)
	plan := func() iac.Change {
		var out iacPlanResponse
		if code := iacCall(t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apply/plan", body), &out); code != http.StatusOK {
			t.Fatalf("plan = %d", code)
		}
		return out.Plan.Changes[0]
	}

	if c := plan(); c.Action != iac.ActionCreate || len(c.Warnings) != 0 {
		t.Fatalf("no policy: %+v", c)
	}

	setOrgPolicy(t, rt, cookie, `{"forbid_latest_tag":{"mode":"warn"}}`)
	c := plan()
	if c.Action != iac.ActionCreate || len(c.Warnings) != 1 || !strings.Contains(c.Warnings[0], "policy_latest_tag_forbidden") {
		t.Fatalf("warn mode: %+v", c)
	}

	setOrgPolicy(t, rt, cookie, `{"forbid_latest_tag":{"mode":"enforce"}}`)
	c = plan()
	if c.Action != iac.ActionError || !strings.Contains(c.Reason, "policy_latest_tag_forbidden") {
		t.Fatalf("enforce mode: %+v", c)
	}
	if strings.Contains(jsonBody(t, c), "hunter2") {
		t.Fatal("policy message leaks an env value")
	}

	// A plan that errors on policy must not apply, and no override can come from a file.
	var applied iacApplyResponse
	applyBody := iacRequestBody(t, policyIaCDocs, map[string]any{"override_policy": true, "override_policy_reason": "x"})
	iacCall(t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apply", applyBody), &applied)
	if apps, _ := db.ListDesiredServices(t.Context()); len(apps) != 0 {
		t.Fatalf("apply created an app despite an enforced policy: %+v", apps)
	}
}

func TestPlainWritesCannotBypassDeployPolicy(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	setOrgPolicy(t, rt, cookie, `{"allowed_registries":{"mode":"enforce","values":["ghcr.io"]}}`)

	put := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web",
		`{"image":"nginx:2","port":80,"override_policy":true,"override_policy_reason":"sneak"}`))
	if put.Code != http.StatusUnprocessableEntity || !strings.Contains(put.Body.String(), "policy_registry_not_allowed") {
		t.Fatalf("image change via PUT = %d %s", put.Code, put.Body)
	}
	if svc, _ := db.GetDesiredService(t.Context(), "web"); svc.Image != "nginx:1" {
		t.Fatalf("blocked PUT changed the image to %q", svc.Image)
	}
	if evs, _ := db.ListAppEvents(t.Context(), "web", nil, time.Time{}, []string{appEventPolicyOverride}, 10); len(evs) != 0 {
		t.Fatal("a PUT recorded a policy override")
	}

	create := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps", `{"name":"fresh","image":"nginx:3","port":80}`))
	if create.Code != http.StatusUnprocessableEntity || !strings.Contains(create.Body.String(), "policy_registry_not_allowed") {
		t.Fatalf("create = %d %s", create.Code, create.Body)
	}

	ok := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web", `{"image":"ghcr.io/acme/web:2","port":80}`))
	if ok.Code >= http.StatusBadRequest {
		t.Fatalf("allowed registry = %d %s", ok.Code, ok.Body)
	}
}
