package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsAgentSafe_DryRunThenApply(t *testing.T) {
	const probe = "sk-agent-safe-probe-value"
	var calls, bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		calls = append(calls, r.Method+" "+r.URL.Path)
		bodies = append(bodies, string(body))
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/egress-policy") {
			var req setAppEgressPolicyRequest
			_ = json.Unmarshal(body, &req)
			_ = json.NewEncoder(w).Encode(appEgressPolicyResource{AppName: "bot", Mode: req.Mode, Allow: req.Allow})
			return
		}
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	args := []string{"apps", "agent-safe", "bot", "--allow", "github.com:443",
		"--broker", "openai=https://api.openai.com/v1@OPENAI_KEY", "--prefix", "Bearer ", "--api-url", srv.URL}

	dry, _ := runCLIExpectOK(t, args)
	if len(calls) != 0 {
		t.Fatalf("dry run made API calls: %v", calls)
	}
	if !strings.Contains(dry, "dry run") || !strings.Contains(dry, "api.openai.com:443") {
		t.Errorf("dry run output = %q, want plan with the broker host allowed", dry)
	}

	out, _ := runCLIExpectOK(t, append(args, "--apply"))
	want := []string{"PUT /api/v1/apps/bot/egress-policy", "PUT /api/v1/apps/bot/credential-brokers"}
	if strings.Join(calls, "|") != strings.Join(want, "|") {
		t.Fatalf("calls = %v, want %v in order", calls, want)
	}
	if !strings.Contains(bodies[0], `"host":"api.openai.com"`) || !strings.Contains(bodies[1], `"stored_key":"OPENAI_KEY"`) {
		t.Errorf("bodies = %v, want allowlist with the upstream host and route naming the stored key", bodies)
	}
	if strings.Contains(out+strings.Join(bodies, ""), probe) || !strings.Contains(out, "OPENAI_KEY via route openai") {
		t.Errorf("apply output = %q, want key name only and no secret value", out)
	}
}
