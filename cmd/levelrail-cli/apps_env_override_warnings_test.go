package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_EnvOverrideSaveWarnings(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"benv_1","key":"SHARED","value":"v","warnings":[{"key":"SHARED","code":"x","message":"check this"}]}`))
	}))
	defer srv.Close()

	for _, args := range [][]string{
		{"apps", "preview-env", "set", "web", "SHARED", "--value", "v"},
		{"apps", "branch-env", "set", "web", "SHARED", "--branch", "main", "--value", "v"},
	} {
		stdout, stderr := runCLIExpectOK(t, append(args, "--json", "--api-url", srv.URL))
		if !strings.Contains(stderr, "warning: SHARED: check this") {
			t.Errorf("%v stderr = %q, want the warning", args, stderr)
		}
		if !strings.Contains(stdout, `"warnings"`) {
			t.Errorf("%v stdout = %q, want warnings kept in JSON", args, stdout)
		}
	}
}
