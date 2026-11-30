package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const warnText = "plain http to a private backend"

func warnServer(t *testing.T, withWarning bool) *httptest.Server {
	t.Helper()
	var w []string
	if withWarning {
		w = []string{warnText}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/test"):
			_ = json.NewEncoder(rw).Encode(map[string]any{"ok": true, "warnings": w})
		case r.URL.Path == "/api/v1/settings/secret-providers" && r.Method == http.MethodGet:
			_ = json.NewEncoder(rw).Encode(map[string]any{"providers": []map[string]any{{"name": "lab", "type": "infisical", "project": "p", "environment": "e", "warnings": w}}})
		default:
			_ = json.NewEncoder(rw).Encode(map[string]any{"enabled": true, "address": "http://10.0.0.5:8200", "auth_method": "token", "mount_path": "secret", "warnings": w})
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSecretWarnings_HumanStderr(t *testing.T) {
	srv := warnServer(t, true)
	for _, args := range [][]string{
		{"secrets", "provider", "list"},
		{"secrets", "provider", "test", "lab"},
		{"vault", "get"},
		{"vault", "set", "--address", "http://10.0.0.5:8200", "--enabled"},
	} {
		stdout, stderr := runCLIExpectOK(t, append(args, "--api-url", srv.URL))
		if !strings.Contains(stderr, "warning: "+warnText) {
			t.Errorf("%v stderr = %q, want warning line", args, stderr)
		}
		if strings.Contains(stdout, "warning") {
			t.Errorf("%v stdout = %q, must not hold warnings", args, stdout)
		}
	}
}

func TestSecretWarnings_JSONKeepsField(t *testing.T) {
	srv := warnServer(t, true)
	for _, args := range [][]string{
		{"secrets", "provider", "test", "lab"},
		{"vault", "get"},
	} {
		stdout, stderr := runCLIExpectOK(t, append(args, "--json", "--api-url", srv.URL))
		if !strings.Contains(stdout, `"warnings"`) || !strings.Contains(stdout, warnText) {
			t.Errorf("%v stdout = %q, want warnings field", args, stdout)
		}
		if stderr != "" {
			t.Errorf("%v stderr = %q, want empty", args, stderr)
		}
	}
	stdout, _ := runCLIExpectOK(t, []string{"secrets", "provider", "list", "--json", "--api-url", srv.URL})
	if !strings.Contains(stdout, warnText) {
		t.Errorf("list json = %q, want warnings", stdout)
	}
}

func TestSecretWarnings_NoneNoOutput(t *testing.T) {
	srv := warnServer(t, false)
	for _, args := range [][]string{
		{"secrets", "provider", "list"},
		{"secrets", "provider", "test", "lab"},
		{"vault", "get"},
	} {
		_, stderr := runCLIExpectOK(t, append(args, "--api-url", srv.URL))
		if stderr != "" {
			t.Errorf("%v stderr = %q, want empty", args, stderr)
		}
	}
	stdout, _ := runCLIExpectOK(t, []string{"vault", "get", "--json", "--api-url", srv.URL})
	if strings.Contains(stdout, "warnings") {
		t.Errorf("stdout = %q, warnings must be omitted when empty", stdout)
	}
}
