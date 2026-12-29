package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun_AppsSecretsRotationReplace_Apply(t *testing.T) {
	const value = "sentinel-new-value"
	valueFile := filepath.Join(t.TempDir(), "value")
	if err := os.WriteFile(valueFile, []byte(value+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, apply := range []bool{false, true} {
		restarts := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case servePendingChanges(w, r, true):
			case strings.HasSuffix(r.URL.Path, "/apply-pending"):
				restarts++
				w.WriteHeader(http.StatusAccepted)
				_, _ = w.Write([]byte(`{}`))
			default:
				_, _ = w.Write([]byte(`{"key":"API_KEY","last_rotated_at":"2026-12-28T00:00:00Z"}`))
			}
		}))
		args := []string{"apps", "secrets", "rotation", "replace", "web", "API_KEY", "--value-file", valueFile, "--yes", "--api-url", srv.URL}
		if apply {
			args = append(args, "--apply")
		}
		stdout, stderr := runCLIExpectOK(t, args)
		srv.Close()

		wantRestarts := 0
		if apply {
			wantRestarts = 1
		}
		if restarts != wantRestarts {
			t.Errorf("apply=%v: restarts = %d, want %d", apply, restarts, wantRestarts)
		}
		hint := "apps apply web (or pass --apply)"
		if got := strings.Contains(stdout, hint); got == apply {
			t.Errorf("apply=%v: command hint shown = %v (stdout=%q)", apply, got, stdout)
		}
		if strings.Contains(stdout+stderr, value) {
			t.Errorf("apply=%v: output contains the secret value", apply)
		}
	}
}
