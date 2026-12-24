package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_AppsPreviewsApprove_RequiresYesThenPostsConfirm(t *testing.T) {
	var gotMethod, gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotMethod, gotPath, gotBody = r.Method, r.URL.Path, string(b)
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"status":"deploying"}`))
	}))
	defer srv.Close()

	var outBuf, errBuf bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "previews", "approve", "web", "42", "--api-url", srv.URL}, &outBuf, &errBuf, envMap())
	if got == exitOK || gotPath != "" {
		t.Fatalf("approve without --yes: exit = %d, request path = %q, want a refusal before any request", got, gotPath)
	}
	if !strings.Contains(errBuf.String(), "fork") || !strings.Contains(errBuf.String(), "secrets") {
		t.Errorf("stderr = %q, want the security implication in plain words", errBuf.String())
	}

	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "approve", "web", "42", "--sha", "abc1234", "--yes", "--api-url", srv.URL})
	if gotMethod != http.MethodPost || gotPath != "/api/v1/apps/web/previews/42/approve" || !strings.Contains(gotBody, `"confirm":true`) || !strings.Contains(gotBody, `"head_sha":"abc1234"`) {
		t.Errorf("request = %s %s %s", gotMethod, gotPath, gotBody)
	}
	if !strings.Contains(stdout, "approved") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestRun_AppsPreviewsLimits_ShowsAndSetsPolicy(t *testing.T) {
	var gotMethod, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotMethod, gotBody = r.Method, string(b)
		_ = json.NewEncoder(w).Encode(apiclient.PreviewPolicyResource{OnLimit: "reject", TTLHours: 12, EffectiveTTLHours: 12, MaxPerApp: 5, LiveCount: 2, MaxTotal: 0, LiveTotal: 3})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "limits", "web", "--api-url", srv.URL})
	if gotMethod != http.MethodGet || !strings.Contains(stdout, "2 of 5") || !strings.Contains(stdout, "unlimited") || !strings.Contains(stdout, "wait for approval") {
		t.Errorf("show: method = %s, stdout = %q", gotMethod, stdout)
	}

	runCLIExpectOK(t, []string{"apps", "previews", "limits", "web", "--on-limit", "reject", "--allow-forks", "--ttl-hours", "12", "--api-url", srv.URL})
	if gotMethod != http.MethodPut || !strings.Contains(gotBody, `"on_limit":"reject"`) || !strings.Contains(gotBody, `"allow_fork_previews":true`) || !strings.Contains(gotBody, `"ttl_hours":12`) {
		t.Errorf("set: method = %s, body = %s", gotMethod, gotBody)
	}
}

func TestRun_AppsPreviewsList_AcrossAllApps(t *testing.T) {
	var gotPath string
	srv := newListEchoServer(t, &gotPath, apiclient.PreviewsOverview{
		Previews: []apiclient.PreviewEnvironmentResource{{AppName: "web", PRNumber: 7, PreviewAppID: "web-pr-7", Status: "awaiting_approval", ExpiresAt: "2026-10-01T00:00:00Z"}},
	})
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "list", "--api-url", srv.URL})
	if gotPath != "/api/v1/previews" || !strings.Contains(stdout, "awaiting_approval") || !strings.Contains(stdout, "2026-10-01") {
		t.Errorf("path = %q, stdout = %q", gotPath, stdout)
	}
}

func TestRun_PreviewsAlias_ExtendSettingsAndDelete(t *testing.T) {
	var gotMethod, gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotMethod, gotPath, gotBody = r.Method, r.URL.Path, string(b)
		switch {
		case strings.HasSuffix(r.URL.Path, "/extend"):
			_ = json.NewEncoder(w).Encode(apiclient.PreviewEnvironmentResource{PRNumber: 42, ExpiresAt: "2026-10-12T00:00:00Z", Extended: true})
		case strings.HasSuffix(r.URL.Path, "/preview-policy"):
			_ = json.NewEncoder(w).Encode(apiclient.PreviewPolicyResource{OnLimit: "evict_oldest", EffectiveMemory: "256Mi", EffectiveCPU: 0.25, DatabaseStrategy: "none", EffectiveIdleSleepMinutes: 30})
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"previews", "extend", "web", "42", "--hours", "48", "--api-url", srv.URL})
	if gotPath != "/api/v1/apps/web/previews/42/extend" || !strings.Contains(gotBody, `"hours":48`) || !strings.Contains(stdout, "2026-10-12") {
		t.Errorf("extend: path = %s body = %s stdout = %q", gotPath, gotBody, stdout)
	}

	stdout, _ = runCLIExpectOK(t, []string{"previews", "settings", "web", "--database", "fresh", "--max-previews", "3", "--api-url", srv.URL})
	if gotMethod != http.MethodPut || !strings.Contains(gotBody, `"database_strategy":"fresh"`) || !strings.Contains(gotBody, `"max_previews":3`) {
		t.Errorf("settings set: method = %s body = %s", gotMethod, gotBody)
	}
	if !strings.Contains(stdout, "256Mi") {
		t.Errorf("settings stdout = %q, want effective memory", stdout)
	}

	runCLIExpectOK(t, []string{"previews", "settings", "web", "--api-url", srv.URL})
	if gotMethod != http.MethodGet {
		t.Errorf("settings show: method = %s, want GET", gotMethod)
	}

	runCLIExpectOK(t, []string{"previews", "delete", "web", "42", "--api-url", srv.URL})
	if gotPath != "/api/v1/apps/web/previews/42/teardown" {
		t.Errorf("delete: path = %s", gotPath)
	}
}

func TestRun_AppsPreviewsSettings_MigrateAndImageFlags(t *testing.T) {
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		_ = json.NewEncoder(w).Encode(apiclient.PreviewPolicyResource{MigrateCommand: "npm run migrate", EffectiveMigrateTimeoutSeconds: 90, ImageTagTemplate: "ghcr.io/o/a:pr-{number}"})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "settings", "web", "--migrate-command", "npm run migrate", "--migrate-timeout", "90", "--image-tag-template", "ghcr.io/o/a:pr-{number}", "--api-url", srv.URL})
	for _, want := range []string{`"migrate_command":"npm run migrate"`, `"migrate_timeout_seconds":90`, `"image_tag_template":"ghcr.io/o/a:pr-{number}"`} {
		if !strings.Contains(gotBody, want) {
			t.Errorf("body %s missing %s", gotBody, want)
		}
	}
	if !strings.Contains(stdout, "timeout 90s") || !strings.Contains(stdout, "ghcr.io/o/a:pr-{number}") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestRun_AppsPreviewsSettings_SendsTriggerFilters(t *testing.T) {
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		_ = json.NewEncoder(w).Encode(apiclient.PreviewPolicyResource{TargetBranches: []string{"main", "release/*"}, RequireLabels: []string{"preview"}})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "settings", "web", "--target-branches", "main, release/*", "--head-exclude", "dependabot/*", "--require-labels", "preview", "--api-url", srv.URL})
	for _, want := range []string{`"target_branches":["main","release/*"]`, `"head_exclude":["dependabot/*"]`, `"require_labels":["preview"]`} {
		if !strings.Contains(gotBody, want) {
			t.Errorf("body = %s, want %s", gotBody, want)
		}
	}
	if !strings.Contains(stdout, "target branches") {
		t.Errorf("stdout = %q", stdout)
	}
}
