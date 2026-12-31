package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_BackupsTriggerAllWait(t *testing.T) {
	for name, tc := range map[string]struct {
		status  string
		timeout string
		want    int
	}{
		"succeeded": {"succeeded", "5s", exitOK},
		"failed":    {"failed", "5s", exitDeployFailed},
		"timed out": {"running", "50ms", exitDeployTimeout},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == http.MethodPost:
					w.WriteHeader(http.StatusAccepted)
					_, _ = io.WriteString(w, `{"id":"op1","status":"running"}`)
				case strings.HasSuffix(r.URL.Path, "/databases"):
					_, _ = io.WriteString(w, `[{"name":"main","backup_target_id":"t"}]`)
				default:
					_, _ = io.WriteString(w, `[{"id":"op1","status":"`+tc.status+`"}]`)
				}
			}))
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			got := run("levelrail", []string{"backups", "trigger", "--all", "--wait", "--timeout", tc.timeout, "--api-url", srv.URL}, &stdout, &stderr, envMap())
			if got != tc.want || !strings.Contains(stdout.String(), "main: ") || !strings.Contains(stdout.String(), tc.status) {
				t.Fatalf("exit = %d, want %d; stdout %q stderr %q", got, tc.want, stdout.String(), stderr.String())
			}
		})
	}
}
