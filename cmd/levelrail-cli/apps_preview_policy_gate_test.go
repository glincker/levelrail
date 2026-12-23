package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const cliGatePassword = "generated-gate-pw-0123456789"

func fakeGateServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/apps/web/preview-policy/reveal-gate-password":
			_ = json.NewEncoder(w).Encode(map[string]any{"username": "preview", "password": cliGatePassword, "generated": true})
		case "/api/v1/apps/web/preview-policy/rotate-gate-password":
			_ = json.NewEncoder(w).Encode(map[string]any{"rotated": true, "previews_updated": 2, "failed_domains": []string{"a.example.com"}, "kept_domains": []string{"own.example.com"}})
		case "/api/v1/apps/web/preview-policy":
			_ = json.NewEncoder(w).Encode(map[string]any{"gate_kept_domains": []string{"own.example.com"}})
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAppsPreviewPolicyReveal_PasswordOnlyOnStdoutWithWarning(t *testing.T) {
	srv := fakeGateServer(t)
	asked := stubPrompts(t, "pw")
	stdout, stderr := runCLIExpectOK(t, []string{"apps", "preview-policy", "reveal-gate-password", "web", "--api-url", srv.URL})
	if !strings.Contains(stdout, cliGatePassword) || strings.Contains(stderr, cliGatePassword) {
		t.Fatalf("stdout = %q stderr = %q", stdout, stderr)
	}
	if !strings.Contains(stderr, "Do not paste") || len(*asked) != 1 {
		t.Fatalf("stderr = %q prompts = %v", stderr, *asked)
	}
}

func TestAppsPreviewPolicyRotate_NeverPrintsAPassword(t *testing.T) {
	srv := fakeGateServer(t)
	stubPrompts(t, "pw")
	stdout, stderr := runCLIExpectOK(t, []string{"apps", "preview-policy", "rotate-gate-password", "web", "--api-url", srv.URL})
	if !strings.Contains(stdout, "2 running previews updated") || !strings.Contains(stderr, "a.example.com") || !strings.Contains(stdout, "were not changed: own.example.com") || strings.Contains(stdout+stderr, "password:") {
		t.Fatalf("stdout = %q stderr = %q", stdout, stderr)
	}
}

func TestAppsPreviewsSettings_NamesDomainsTheGateChangeKept(t *testing.T) {
	srv := fakeGateServer(t)
	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "settings", "web", "--gate=false", "--api-url", srv.URL})
	if !strings.Contains(stdout, "have their own password and were not changed: own.example.com") {
		t.Fatalf("stdout = %q", stdout)
	}
}
