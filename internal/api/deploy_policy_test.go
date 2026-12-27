package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestDeployPolicyEnforcedAndOverridden(t *testing.T) {
	rt, _, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	put := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/deploy-policies/org/org",
		`{"rules":{"allowed_registries":{"mode":"enforce","values":["ghcr.io"]},"require_readiness_probe":{"mode":"warn"}}}`))
	if put.Code != http.StatusOK {
		t.Fatalf("put = %d %s", put.Code, put.Body)
	}

	blocked := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"nginx:2"}`))
	if blocked.Code != http.StatusUnprocessableEntity {
		t.Fatalf("blocked = %d %s", blocked.Code, blocked.Body)
	}
	var body policyViolationBody
	_ = json.Unmarshal(blocked.Body.Bytes(), &body)
	if body.Code != policy.CodeViolation || len(body.Violations) != 1 || body.Violations[0].Code != policy.CodeRegistryNotAllowed || body.Violations[0].NextAction == "" {
		t.Fatalf("body = %+v", body)
	}

	noReason := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"nginx:2","override_policy":true}`))
	if noReason.Code != http.StatusBadRequest || !strings.Contains(noReason.Body.String(), policyOverrideReasonCode) {
		t.Fatalf("override without reason = %d %s", noReason.Code, noReason.Body)
	}
	ok := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"nginx:2","override_policy":true,"override_policy_reason":"hotfix","override_policy_codes":["policy_registry_not_allowed"]}`))
	if ok.Code >= http.StatusBadRequest {
		t.Fatalf("override = %d %s", ok.Code, ok.Body)
	}
}

// An override waives what the caller saw, not every rule that happens to block.
func TestDeployPolicyOverrideNamesEveryViolation(t *testing.T) {
	rt, _, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	if put := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/deploy-policies/org/org",
		`{"rules":{"allowed_registries":{"mode":"enforce","values":["ghcr.io"]},"forbid_latest_tag":{"mode":"enforce"}}}`)); put.Code != http.StatusOK {
		t.Fatalf("put = %d %s", put.Code, put.Body)
	}
	for codes, want := range map[string]int{
		``: http.StatusUnprocessableEntity,
		`,"override_policy_codes":["policy_registry_not_allowed"]`:                               http.StatusUnprocessableEntity,
		`,"override_policy_codes":["policy_registry_not_allowed","policy_latest_tag_forbidden"]`: http.StatusOK,
	} {
		rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys",
			`{"image":"nginx:latest","override_policy":true,"override_policy_reason":"hotfix"`+codes+`}`))
		if want == http.StatusOK {
			if rec.Code >= http.StatusBadRequest {
				t.Errorf("codes %q = %d %s", codes, rec.Code, rec.Body)
			}
			continue
		}
		var body policyViolationBody
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != want || len(body.Violations) != 2 || !strings.Contains(body.Error, "latest") {
			t.Errorf("codes %q = %d %s, want both violations", codes, rec.Code, rec.Body)
		}
	}
}

func TestDeployPolicyDryRunAndValidation(t *testing.T) {
	rt, _, cookie := newSafetyRouter(t, stubResolver{})
	check := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/deploy-policies/check",
		`{"scope":"org","scope_id":"org","rules":{"max_replicas":{"mode":"enforce","limit":1},"require_readiness_probe":{"mode":"enforce"}}}`))
	if check.Code != http.StatusOK {
		t.Fatalf("check = %d %s", check.Code, check.Body)
	}
	var res policyCheckResult
	_ = json.Unmarshal(check.Body.Bytes(), &res)
	if res.Checked != 1 || res.Failing != 1 || len(res.Apps) != 1 || res.Apps[0].App != "web" {
		t.Fatalf("result = %+v", res)
	}

	bad := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/deploy-policies/org/org", `{"rules":{"max_cpu":{"mode":"enforce"}}}`))
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("invalid rules = %d, want 400", bad.Code)
	}
	list := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/deploy-policies", ""))
	if list.Code != http.StatusOK || strings.TrimSpace(list.Body.String()) != "[]" {
		t.Fatalf("list = %d %s", list.Code, list.Body)
	}
}

func TestDeployPolicyImageSignatureFailsClosed(t *testing.T) {
	rt, _, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	put := func(mode string) {
		t.Helper()
		res := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/deploy-policies/org/org",
			`{"rules":{"require_image_signature":{"mode":"`+mode+`"}}}`))
		if res.Code != http.StatusOK {
			t.Fatalf("put %s = %d %s", mode, res.Code, res.Body)
		}
	}
	refused := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/deploy-policies/org/org",
		`{"rules":{"require_image_signature":{"mode":"enforce"}}}`))
	if refused.Code != http.StatusUnprocessableEntity || !strings.Contains(refused.Body.String(), policySignersRequiredCode) {
		t.Fatalf("enforce without signers = %d %s", refused.Code, refused.Body)
	}
	if _, err := rt.RuntimeSettings().Set(context.Background(), runtimesettings.KeyPolicyImageSigners,
		json.RawMessage(`["keyless:https://issuer.example|id@example.com"]`), "test"); err != nil {
		t.Fatal(err)
	}
	put("enforce")
	blocked := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"ghcr.io/acme/app:1"}`))
	if blocked.Code != http.StatusUnprocessableEntity {
		t.Fatalf("enforced with an unpinned image = %d %s", blocked.Code, blocked.Body)
	}
	var body policyViolationBody
	_ = json.Unmarshal(blocked.Body.Bytes(), &body)
	if len(body.Violations) != 1 || body.Violations[0].Code != policy.CodeSignatureUnverified {
		t.Fatalf("violations = %+v", body.Violations)
	}
	put("warn")
	if ok := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"ghcr.io/acme/app:1"}`)); ok.Code >= http.StatusBadRequest {
		t.Fatalf("warn mode blocked a deploy: %d %s", ok.Code, ok.Body)
	}
	put("off")
	if ok := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"ghcr.io/acme/app:1"}`)); ok.Code >= http.StatusBadRequest {
		t.Fatalf("off mode blocked a deploy: %d %s", ok.Code, ok.Body)
	}
}
