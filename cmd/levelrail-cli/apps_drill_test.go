package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newDrillServer(t *testing.T, drillStatus string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/apps/web/restore-proof":
			_, _ = w.Write([]byte(`{"app":"web","state":"never","proven":0,"total":1,"resources":[{"kind":"volume","name":"data","state":"never","latest_backup_id":"bh_1"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/backups/drills":
			_, _ = w.Write([]byte(`{"id":"dr_1"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/backups/drills/dr_1":
			_, _ = w.Write([]byte(`{"id":"dr_1","status":"` + drillStatus + `"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRun_AppsDrill_Passed(t *testing.T) {
	srv := newDrillServer(t, "passed")
	stdout, _ := runCLIExpectOK(t, []string{"apps", "drill", "web", "--api-url", srv.URL})
	if !strings.Contains(stdout, "volume data") || !strings.Contains(stdout, "passed") {
		t.Errorf("stdout = %q, want the drilled volume and a passed result", stdout)
	}
}

func TestRun_AppsDrill_FailedExitsNonZero(t *testing.T) {
	srv := newDrillServer(t, "failed")
	var out, errb strings.Builder
	got := run("levelrail-cli-test", []string{"apps", "drill", "web", "--api-url", srv.URL}, &out, &errb, envMap())
	if got != exitCheckFailed {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitCheckFailed, out.String(), errb.String())
	}
}

func TestRun_AppsDrill_MissingApp(t *testing.T) {
	var out, errb strings.Builder
	got := run("levelrail-cli-test", []string{"apps", "drill"}, &out, &errb, envMap())
	if got != exitUsage {
		t.Fatalf("exit = %d, want %d", got, exitUsage)
	}
}

func TestRun_AppsDrill_LocalOnlyJSONIsConflictAndRealCommand(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"app":"web","state":"none","local_only":true,"resources":[]}`))
	}))
	t.Cleanup(srv.Close)
	var out, errb strings.Builder
	run("levelrail-cli-test", []string{"apps", "drill", "web", "--json", "--api-url", srv.URL}, &out, &errb, envMap())
	all := out.String() + errb.String()
	if strings.Contains(all, `"network"`) || strings.Contains(all, "could not reach") {
		t.Errorf("local-only drill must not report network: %s", all)
	}
	if !strings.Contains(all, `"conflict"`) || !strings.Contains(all, "backup-targets create") || strings.Contains(all, "backups targets add") {
		t.Errorf("want conflict code and the real command, got %s", all)
	}
}
