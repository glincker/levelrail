package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// waitBatchServer answers "METHOD /path" keys with a fixed JSON body and records every request.
func waitBatchServer(t *testing.T, routes map[string]string) (string, func() []string) {
	t.Helper()
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.Path
		seen = append(seen, key)
		body, ok := routes[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []string { srv.Close(); return seen }
}

func TestRun_UpgradeRollbackNeedsYes(t *testing.T) {
	url, seen := waitBatchServer(t, nil)
	var stdout, stderr bytes.Buffer
	got := run("cli", []string{"upgrade", "rollback", "att_1", "--api-url", url}, &stdout, &stderr, envMap())
	if got == exitOK {
		t.Fatal("exit = 0 without --yes")
	}
	if !strings.Contains(stderr.String(), "cli upgrade rollback att_1 --yes") {
		t.Errorf("stderr = %q, want the full command", stderr.String())
	}
	if reqs := seen(); len(reqs) != 0 {
		t.Errorf("requests = %v, want none", reqs)
	}
}

func TestRun_VerifyAndUpgradeWait(t *testing.T) {
	verify := []string{"backups", "verify", "main", "--backup", "bkh_1", "--wait"}
	volume := []string{"app-volume-backups", "verify", "web", "data", "--backup", "bkh_1", "--wait"}
	upgrade := []string{"databases", "upgrade-now", "main", "16.11", "--confirm", "main", "--wait"}
	external := []string{"databases", "external-backups", "main", "--run", "--wait"}
	verifyRoutes := func(base, status string) map[string]string {
		return map[string]string{
			"POST " + base + "/verify":       `{"id":"bkv_1","status":"running"}`,
			"GET " + base + "/verifications": `[{"id":"bkv_1","status":"` + status + `","size_match":true,"format_valid":true}]`,
		}
	}
	upgradeRoutes := func(state string) map[string]string {
		return map[string]string{
			"POST /api/v1/databases/main/upgrade-now": `{"id":"dbu_1","state":"pending","timings":{}}`,
			"GET /api/v1/databases/main/upgrades":     `{"history":[{"id":"dbu_1","state":"` + state + `","reason":"health check failed","timings":{}}]}`,
		}
	}
	externalRoutes := func(status string) map[string]string {
		return map[string]string{
			"POST /api/v1/external-databases/main/backups": `{"id":"xbr_1","status":"running"}`,
			"GET /api/v1/external-databases/main/backups":  `{"runs":[{"id":"xbr_1","status":"` + status + `"}]}`,
		}
	}
	const db = "/api/v1/databases/main/backups/bkh_1"
	const vol = "/api/v1/apps/web/volumes/data/backups/bkh_1"
	tests := []struct {
		name   string
		args   []string
		routes map[string]string
		code   int
		want   string
	}{
		{"verify passed", verify, verifyRoutes(db, "passed"), exitOK, "passed"},
		{"verify failed", verify, verifyRoutes(db, "failed"), exitDeployFailed, "checksum mismatch"},
		{"verify timeout", append(append([]string{}, verify...), "--timeout", "50ms"), verifyRoutes(db, "running"), exitDeployTimeout, "cli backups verifications main --backup bkh_1"},
		{"volume failed", volume, verifyRoutes(vol, "failed"), exitDeployFailed, "failed"},
		{"upgrade succeeded", upgrade, upgradeRoutes("succeeded"), exitOK, "succeeded"},
		{"upgrade reverted", upgrade, upgradeRoutes("reverted"), exitDeployFailed, "reverted"},
		{"upgrade failed", upgrade, upgradeRoutes("failed"), exitDeployFailed, "health check failed"},
		{"external failed", external, externalRoutes("failed"), exitDeployFailed, "failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			url, _ := waitBatchServer(t, tt.routes)
			var stdout, stderr bytes.Buffer
			got := run("cli", append(append([]string{}, tt.args...), "--api-url", url), &stdout, &stderr, envMap())
			if got != tt.code {
				t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, tt.code, stdout.String(), stderr.String())
			}
			if !strings.Contains(stdout.String(), tt.want) {
				t.Errorf("stdout = %q, want %q", stdout.String(), tt.want)
			}
		})
	}
}

func TestRun_AppsBuildsTriggerWaitFailed(t *testing.T) {
	url, _ := waitBatchServer(t, map[string]string{
		"POST /api/v1/apps/web/builds":       `{"id":"dep_1"}`,
		"GET /api/v1/apps/web/deploys/dep_1": `{"id":"dep_1","outcome":"failed"}`,
		"GET /api/v1/apps/web/deploys":       `[{"id":"dep_1","outcome":"failed"}]`,
	})
	var stdout, stderr bytes.Buffer
	got := run("cli", []string{"apps", "builds", "trigger", "web", "--repo", "https://example.com/a.git", "--ref", "main", "--build-type", "dockerfile", "--wait", "--api-url", url}, &stdout, &stderr, envMap())
	if got != exitDeployNotHealthy {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitDeployNotHealthy, stdout.String(), stderr.String())
	}
}

func TestRun_NodesRuntimeUpdateWaitFailedRun(t *testing.T) {
	var started bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/patch/runs") && started:
			_, _ = io.WriteString(w, `[{"id":"run_2","status":"failed","error":"apt failed"}]`)
		case strings.HasSuffix(r.URL.Path, "/patch/runs"):
			_, _ = io.WriteString(w, `[]`)
		case r.Method == http.MethodPost:
			started = true
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, `{}`)
		default:
			_, _ = io.WriteString(w, `{"supported":true,"fingerprint":"f"}`)
		}
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("cli", []string{"nodes", "runtime-update", "local", "--confirm", "docker", "--wait", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got != exitDeployFailed {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitDeployFailed, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "apt failed") {
		t.Errorf("stdout = %q, want the run error", stdout.String())
	}
}

func TestPrintPromoteResultNamesStatusCommand(t *testing.T) {
	url, _ := waitBatchServer(t, map[string]string{"POST /api/v1/databases/main/copies/n2/promote": `{"promotion_id":"p1","node_id":"n2","ready":true}`})
	var stdout, stderr bytes.Buffer
	run("cli", []string{"databases", "replica", "promote", "main", "--node", "n2", "--fence", "holder-lost", "--api-url", url}, &stdout, &stderr, envMap())
	if !strings.Contains(stdout.String(), "cli databases replica status main") {
		t.Errorf("stdout = %q stderr = %q, want the status command", stdout.String(), stderr.String())
	}
}

func TestRun_PromoteSaysExecutionIsOff(t *testing.T) {
	for _, tc := range []struct {
		value string
		warns bool
	}{{"false", true}, {"true", false}} {
		url, _ := waitBatchServer(t, map[string]string{
			"POST /api/v1/databases/main/copies/n2/promote":          `{"promotion_id":"p1","node_id":"n2","ready":true}`,
			"GET /api/v1/settings/runtime/databases.promote_execute": `{"key":"databases.promote_execute","value":` + tc.value + `}`,
		})
		stdout, _ := runCLIExpectOK(t, []string{"databases", "replica", "promote", "main", "--node", "n2", "--fence", "holder-lost", "--api-url", url})
		if got := strings.Contains(stdout, "promotions is turned off"); got != tc.warns {
			t.Errorf("value %s: warns = %v, stdout = %q", tc.value, got, stdout)
		}
	}
}
