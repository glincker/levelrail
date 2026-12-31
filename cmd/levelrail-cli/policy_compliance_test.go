package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func policyRun(t *testing.T, args []string) (string, string, int) {
	t.Helper()
	var out, errBuf bytes.Buffer
	code := run("levelrail-cli-test", args, &out, &errBuf, envMap())
	return out.String(), errBuf.String(), code
}

func TestPolicyComplianceNoRulesIsNotAPass(t *testing.T) {
	srv := routeServer(t, map[string]any{"GET /api/v1/deploy-policies/compliance": map[string]any{"checked": 3, "rules_on": 0, "apps": []any{}}}, nil)
	out, _, code := policyRun(t, cliArgs(srv, "policy", "compliance"))
	if code != exitOK || !strings.Contains(out, "no rules are on, nothing was checked") || strings.Contains(out, "failing") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	_, errOut, code := policyRun(t, cliArgs(srv, "policy", "compliance", "--fail-on", "enforce"))
	if code != iacExitError || !strings.Contains(errOut, "nothing was checked") {
		t.Fatalf("fail-on code=%d stderr=%q", code, errOut)
	}
}

func TestPolicyComplianceFailOn(t *testing.T) {
	report := func(failing, warning int) map[string]any {
		return map[string]any{"checked": 2, "rules_on": 1, "failing": failing, "warning": warning, "apps": []any{
			map[string]any{"app": "web", "findings": []any{map[string]any{"rule": "require_image_signature", "code": "policy_image_signature_required", "mode": "unknown", "message": "not checked here"}}},
		}}
	}
	for _, tc := range []struct {
		failing, warning int
		failOn           string
		want             int
	}{
		{1, 0, "enforce", iacExitError},
		{0, 1, "enforce", exitOK},
		{0, 1, "warn", iacExitError},
		{0, 0, "warn", exitOK},
		{1, 0, "nonsense", exitValidation},
	} {
		srv := routeServer(t, map[string]any{"GET /api/v1/deploy-policies/compliance": report(tc.failing, tc.warning)}, nil)
		out, errOut, code := policyRun(t, cliArgs(srv, "policy", "compliance", "--fail-on", tc.failOn))
		if code != tc.want {
			t.Errorf("%+v: code=%d stderr=%q", tc, code, errOut)
		}
		if tc.want != exitValidation && !strings.Contains(out, "unknown") {
			t.Errorf("%+v: unknown finding not printed: %q", tc, out)
		}
	}
}

func TestPolicyFixWithoutYesWritesNothing(t *testing.T) {
	was := rollbackPrompts
	rollbackPrompts = func(io.Reader) bool { return false }
	t.Cleanup(func() { rollbackPrompts = was })

	bodies := map[string][]byte{}
	srv := routeServer(t, map[string]any{"POST /api/v1/deploy-policies/fixes": map[string]any{
		"app": "web", "code": "policy_latest_tag_forbidden", "kind": "pin_digest", "restarts": true,
		"changes": []any{map[string]any{"field": "image", "from": "nginx", "to": "nginx@sha256:aa"}},
	}}, bodies)
	out, errOut, code := policyRun(t, cliArgs(srv, "policy", "fix", "web", "policy_latest_tag_forbidden"))
	if code != exitOK || !strings.Contains(out, "preview only, nothing was changed") {
		t.Fatalf("code=%d out=%q stderr=%q", code, out, errOut)
	}
	if got := string(bodies["POST /api/v1/deploy-policies/fixes"]); !strings.Contains(got, `"dry_run":true`) {
		t.Fatalf("last request was not a preview: %s", got)
	}
}

func TestPolicyFixAppliesThePreviewedPlan(t *testing.T) {
	bodies := map[string][]byte{}
	srv := routeServer(t, map[string]any{"POST /api/v1/deploy-policies/fixes": map[string]any{
		"app": "web", "code": "policy_latest_tag_forbidden", "plan_hash": "h1", "applied": true,
	}}, bodies)
	_, errOut, code := policyRun(t, cliArgs(srv, "policy", "fix", "web", "policy_latest_tag_forbidden", "--yes"))
	if code != exitOK {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if got := string(bodies["POST /api/v1/deploy-policies/fixes"]); !strings.Contains(got, `"dry_run":false`) || !strings.Contains(got, `"expected_plan_hash":"h1"`) {
		t.Fatalf("apply request = %s", got)
	}
}
