package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestDeployExtraFlagsSendPolicyOverride(t *testing.T) {
	req := deployExtraFlags{overridePolicy: true, policyReason: "hotfix", policyCodes: "a, b"}.request("nginx", false)
	if !req.OverridePolicy || req.OverridePolicyReason != "hotfix" || !slices.Equal(req.OverridePolicyCodes, []string{"a", "b"}) {
		t.Fatalf("got override=%v reason=%q", req.OverridePolicy, req.OverridePolicyReason)
	}
}

func TestDeployRefusedByPolicyPrintsEveryCode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"error":"blocked","code":"policy_violation","violations":[{"code":"policy_one","message":"m1","next_action":"n1"},{"service":"web-b","code":"policy_two","message":"m2","next_action":"n2"}]}`))
	}))
	defer srv.Close()
	code, _, stderr := runDBCLI("apps", "deploy", "web", "--image", "nginx:2", "--api-url", srv.URL, "--token", "t")
	if code == exitOK || !strings.Contains(stderr, "policy_one") || !strings.Contains(stderr, "web-b:policy_two") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
}
