package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsProjectsStartStop(t *testing.T) {
	tests := []struct {
		action string
		path   string
	}{
		{action: "start", path: "/api/v1/projects/proj_1/start"},
		{action: "stop", path: "/api/v1/projects/proj_1/stop"},
	}
	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			stdout := runStartStopSuccess(t, []string{"apps", "projects", tt.action, "proj_1"}, tt.path, func(w http.ResponseWriter) {
				_ = json.NewEncoder(w).Encode(projectLifecycleResult{
					SucceededApps:      []string{"web"},
					SucceededDatabases: []string{"main"},
				})
			})
			if !strings.Contains(stdout, "1 app(s) and 1 database(s)") {
				t.Errorf("stdout = %q, want the per-resource-type count", stdout)
			}
		})
	}
}

func TestRun_AppsProjectsStartStop_ReportsFailures(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(projectLifecycleResult{
			SucceededApps:   []string{"web"},
			FailedApps:      []string{"worker"},
			FailedDatabases: []string{"main"},
		})
	}))
	defer srv.Close()

	var out, errOut bytes.Buffer
	for _, verb := range []string{"start", "stop"} {
		out.Reset()
		got := run("levelrail-cli-test", []string{"apps", "projects", verb, "proj_1", "--api-url", srv.URL}, &out, &errOut, envMap())
		if got != exitCheckFailed {
			t.Errorf("%s: exit = %d, want %d (stderr=%q)", verb, got, exitCheckFailed, errOut.String())
		}
	}
	stdout := out.String()
	if !strings.Contains(stdout, "failed apps: worker") {
		t.Errorf("stdout = %q, want the failed app listed", stdout)
	}
	if !strings.Contains(stdout, "failed databases: main") {
		t.Errorf("stdout = %q, want the failed database listed", stdout)
	}
}

func TestRun_AppsProjectsStartStop_NotFound(t *testing.T) {
	for _, action := range []string{"start", "stop"} {
		t.Run(action, func(t *testing.T) {
			srv := newJSONErrorServer(t, http.StatusNotFound, `{"error":"project not found"}`)

			stderr := runCLIExpectAPIError(t, []string{"apps", "projects", action, "ghost", "--api-url", srv.URL})
			if !strings.Contains(stderr, "project not found") {
				t.Errorf("stderr = %q, want the server's error message", stderr)
			}
		})
	}
}

func TestRun_AppsProjectsStartStop_NoID(t *testing.T) {
	for _, action := range []string{"start", "stop"} {
		t.Run(action, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			got := run("levelrail-cli-test", []string{"apps", "projects", action}, &stdout, &stderr, envMap())
			if got != exitUsage {
				t.Fatalf("exit = %d, want %d", got, exitUsage)
			}
			if !strings.Contains(stderr.String(), "requires exactly one") {
				t.Errorf("stderr = %q, want a missing-id usage error", stderr.String())
			}
		})
	}
}

func TestRun_AppsProjectsStartStop_Help(t *testing.T) {
	for _, action := range []string{"start", "stop"} {
		t.Run(action, func(t *testing.T) {
			_, stderr := runCLIExpectOK(t, []string{"apps", "projects", action, "-h"})
			if !strings.Contains(stderr, "apps projects "+action) {
				t.Errorf("stderr = %q, want usage text", stderr)
			}
		})
	}
}
