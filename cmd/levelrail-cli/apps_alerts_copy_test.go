package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsAlertsCopy(t *testing.T) {
	var gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		gotPath, gotBody = r.Method+" "+r.URL.Path, string(body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"dry_run":true,"results":[{"app":"api","status":"ok","added":["cpu high"],"skipped":[]}]}`)
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "alerts", "copy", "web", "api", "--dry-run", "--api-url", srv.URL})
	if gotPath != "POST /api/v1/apps/web/alerts/copy" || !strings.Contains(gotBody, `"targets":["api"]`) || !strings.Contains(gotBody, `"dry_run":true`) {
		t.Errorf("request = %s %s", gotPath, gotBody)
	}
	if !strings.Contains(stdout, "would add 1") || !strings.Contains(stdout, "cpu high") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestRun_AppsAlertsCopy_TargetFailed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"results":[{"app":"gone","status":"not_found","message":"app not found"}]}`)
	}))
	defer srv.Close()

	var out, errOut bytes.Buffer
	code := run("levelrail-cli-test", []string{"apps", "alerts", "copy", "web", "gone", "--api-url", srv.URL}, &out, &errOut, envMap())
	if code != exitCheckFailed || !strings.Contains(out.String(), "app not found") {
		t.Errorf("code = %d, stdout = %q", code, out.String())
	}
}

func TestRun_AppsAlertsCopy_NoTarget(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run("levelrail-cli-test", []string{"apps", "alerts", "copy", "web"}, &out, &errOut, envMap()); code != exitUsage {
		t.Errorf("code = %d, want usage error", code)
	}
}
