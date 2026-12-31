package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_AppsCreate_WaitFollowsFirstDeploy(t *testing.T) {
	for _, tc := range []struct {
		outcome string
		want    int
		url     bool
	}{
		{apiclient.DeployOutcomeHealthy, exitOK, true},
		{"failed", exitDeployNotHealthy, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			app := appResource{Name: "web", Image: "web:v1", Port: 8080, DeployAttemptID: "dep_new", AutoDomain: "web.example.test"}
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/apps":
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(app)
			case r.URL.Path == "/api/v1/apps/web":
				_ = json.NewEncoder(w).Encode(app)
			case strings.HasSuffix(r.URL.Path, "/deploys/dep_new"):
				_ = json.NewEncoder(w).Encode(apiclient.DeployAttemptResource{ID: "dep_new", Status: tc.outcome, Outcome: tc.outcome})
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		var stdout, stderr bytes.Buffer
		args := []string{"apps", "create", "--name", "web", "--image", "web:v1", "--port", "8080", "--skip-preflight", "--wait", "--api-url", srv.URL}
		got := run("levelrail-cli-test", args, &stdout, &stderr, envMap())
		srv.Close()
		if got != tc.want || strings.Contains(stdout.String(), "url: https://web.example.test") != tc.url {
			t.Errorf("%s: exit = %d, stdout = %q, stderr = %q", tc.outcome, got, stdout.String(), stderr.String())
		}
		line := `deploy dep_new of "web": ` + tc.outcome
		if n := strings.Count(stdout.String()+stderr.String(), line); n != 1 {
			t.Errorf("%s: result line printed %d times, stdout = %q, stderr = %q", tc.outcome, n, stdout.String(), stderr.String())
		}
	}
}

func TestRun_AppsCreate_PortFromImage(t *testing.T) {
	for _, tc := range []struct {
		name     string
		ports    []int
		status   string
		wantPort int
		wantErr  string
	}{
		{name: "one port is used", ports: []int{9000}, wantPort: 9000},
		{name: "several need a choice", ports: []int{80, 443}, wantErr: "pick one with --port"},
		{name: "none declared", wantErr: "the image declares no port"},
		{name: "unreadable image", status: "fail", wantErr: "the image could not be read: no such tag"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			created := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.URL.Path == "/api/v1/preflight":
					_ = json.NewEncoder(w).Encode(apiclient.PreflightReport{Checks: []apiclient.PreflightCheck{{ID: "image", Status: cmp.Or(tc.status, "pass"), Reason: "no such tag", ImagePorts: tc.ports}}})
				case r.Method == http.MethodPost && r.URL.Path == "/api/v1/apps":
					var body appResource
					_ = json.NewDecoder(r.Body).Decode(&body)
					created = body.Port
					w.WriteHeader(http.StatusCreated)
					_ = json.NewEncoder(w).Encode(body)
				case r.URL.Path == "/api/v1/apps/web":
					_ = json.NewEncoder(w).Encode(appResource{Name: "web", Image: "web:v1", Port: created})
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			args := []string{"apps", "create", "--name", "web", "--image", "web:v1", "--api-url", srv.URL}
			got := run("levelrail-cli-test", args, &stdout, &stderr, envMap())
			if created != tc.wantPort || (got == exitOK) != (tc.wantErr == "") || !strings.Contains(stderr.String(), tc.wantErr) {
				t.Errorf("exit = %d, created port = %d, stderr = %q", got, created, stderr.String())
			}
		})
	}
}
