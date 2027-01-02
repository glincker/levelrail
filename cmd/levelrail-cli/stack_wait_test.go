package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// The first release succeeded in every case, so a result taken from it would exit 0.
func TestRun_ComposeDeployWait(t *testing.T) {
	for _, tc := range []struct {
		name, outcome string
		newAttempt    bool
		want          int
	}{
		{"healthy", "healthy", true, exitOK},
		{"old success then failure", "failed", true, exitDeployFailed},
		{"stopped", "stopped", true, exitDeployFailed},
		{"no new attempt", "", false, exitDeployFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const old = `{"id":"old","status":"succeeded","outcome":"healthy"}`
			var deployed atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				current := `{"id":"new","status":"succeeded","outcome":"` + tc.outcome + `"}`
				body := `[]`
				switch {
				case r.URL.Path == "/api/v1/compose/preview":
					body = `{"valid":true,"services":[]}`
				case r.Method == http.MethodPost:
					deployed.Store(true)
					body = `{"app_id":"stack","services":[{"name":"stack-web"}]}`
				case r.URL.Path == "/api/v1/apps":
					body = `[{"name":"stack-web","status":{"label":"Running","variant":"success"}}]`
				case strings.HasSuffix(r.URL.Path, "/deploys/new"):
					body = current
				case strings.HasSuffix(r.URL.Path, "/deploys/old"):
					body = old
				case strings.HasSuffix(r.URL.Path, "/deploy-attempts") && deployed.Load() && tc.newAttempt:
					body = `[` + current + `,` + old + `]`
				case strings.HasSuffix(r.URL.Path, "/deploy-attempts"):
					body = `[` + old + `]`
				}
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()
			file := filepath.Join(t.TempDir(), "compose.yaml")
			if err := os.WriteFile(file, []byte("services: {}"), 0o600); err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			got := run("levelrail-cli-test", []string{"compose", "deploy", "stack", "-f", file, "--wait", "--timeout", "500ms", "--api-url", srv.URL, "--json"}, &stdout, &stderr, envMap())
			if got != tc.want {
				t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, tc.want, stdout.String(), stderr.String())
			}
		})
	}
}

func TestPrintStackNextSteps(t *testing.T) {
	var out bytes.Buffer
	printStackNextSteps(&out, "lr", []appWaitResult{{App: "s-web", State: waitStateRunning}, {App: "s-db", State: waitStateFailed}})
	for _, want := range []string{"lr apps logs s-db", "lr apps diagnose s-db", "lr apps restart s-db"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "s-web") {
		t.Errorf("running service listed:\n%s", out.String())
	}
}

// Each command must wait on the new attempt, not report success once the request is accepted.
func TestRun_DeployCommandsWaitForFailure(t *testing.T) {
	dir := t.TempDir()
	compose := filepath.Join(dir, "compose.yaml")
	app := filepath.Join(dir, "app.yaml")
	if err := os.WriteFile(compose, []byte("services: {}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app, []byte("version: 1\nservices:\n  web:\n    build: {type: dockerfile}\n    port: 80\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const services = `"services":[{"name":"stack-web"}]`
	for _, tc := range []struct {
		name, post string
		args       []string
		want       int
	}{
		{"deploy-compose", `{"app_id":"stack",` + services + `}`, []string{"apps", "deploy-compose", "stack", "--file", compose}, exitDeployFailed},
		{"compose rollback", `{"app_id":"stack","deploy":{` + services + `}}`, []string{"compose", "rollback", "stack"}, exitDeployFailed},
		{"git compose-deploy", `{"app_id":"stack",` + services + `}`, []string{"apps", "git-source", "compose-deploy", "stack"}, exitDeployFailed},
		{"deploy-spec", `{"app_id":"stack","all_succeeded":true,"services":[{"service_key":"web","service_name":"stack-web"}]}`, []string{"apps", "deploy-spec", "stack", "--file", app, "--repo-url", "https://example.com/x.git", "--ref", "main"}, exitDeployNotHealthy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var deployed atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				const failed = `{"id":"new","status":"failed","outcome":"failed"}`
				body := `[]`
				switch {
				case r.Method == http.MethodPost:
					deployed.Store(true)
					body = tc.post
				case strings.HasSuffix(r.URL.Path, "/deploys/new"):
					body = failed
				case strings.HasSuffix(r.URL.Path, "/deploy-attempts") && deployed.Load():
					body = `[` + failed + `]`
				}
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()
			args := append(tc.args, "--wait", "--timeout", "500ms", "--api-url", srv.URL, "--json")
			var stdout, stderr bytes.Buffer
			if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != tc.want {
				t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, tc.want, stdout.String(), stderr.String())
			}
		})
	}
}
