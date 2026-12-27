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
