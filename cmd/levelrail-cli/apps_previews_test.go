package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsPreviewsList(t *testing.T) {
	var gotPath string
	srv := newListEchoServer(t, &gotPath, []previewEnvironmentResource{
		{PRNumber: 42, PreviewAppID: "web-pr-42", Branch: "feature-x", Status: "active", Domain: "pr-42.web.example.com", UpdatedAt: "2026-08-20T00:00:00Z"},
	})
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "list", "web", "--api-url", srv.URL})
	if gotPath != "/api/v1/apps/web/previews" {
		t.Errorf("path = %q, want /api/v1/apps/web/previews", gotPath)
	}
	if !strings.Contains(stdout, "web-pr-42") || !strings.Contains(stdout, "feature-x") {
		t.Errorf("stdout = %q, want the preview app and branch listed", stdout)
	}
}

func TestRun_AppsPreviewsList_ShowsStale(t *testing.T) {
	var gotPath string
	srv := newListEchoServer(t, &gotPath, []previewEnvironmentResource{
		{PRNumber: 42, PreviewAppID: "web-pr-42", Branch: "feature-x", Status: "active", UpdatedAt: "2020-01-01T00:00:00Z", Stale: true},
	})
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "list", "web", "--api-url", srv.URL})
	if !strings.Contains(stdout, "yes") {
		t.Errorf("stdout = %q, want the STALE column to show yes", stdout)
	}
}

func TestRun_AppsPreviewsList_ShowsEphemeralDatabases(t *testing.T) {
	var gotPath string
	srv := newListEchoServer(t, &gotPath, []previewEnvironmentResource{
		{
			PRNumber: 42, PreviewAppID: "web-pr-42", Branch: "feature-x", Status: "active", UpdatedAt: "2026-08-20T00:00:00Z",
			EphemeralDatabases: []previewEphemeralDatabaseResource{
				{SourceKey: "main", DatabaseName: "web-pr-42-db-main", Engine: "postgres", Status: "provisioned", Ready: appStatusSummary{Label: "Healthy"}},
			},
		},
	})
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "list", "web", "--api-url", srv.URL})
	if !strings.Contains(stdout, "main(Healthy)") {
		t.Errorf("stdout = %q, want the EPHEMERAL DATABASES column to show main(Healthy)", stdout)
	}
}

func TestRun_AppsPreviewsList_NoEphemeralDatabases_ShowsDash(t *testing.T) {
	var gotPath string
	srv := newListEchoServer(t, &gotPath, []previewEnvironmentResource{
		{PRNumber: 42, PreviewAppID: "web-pr-42", Branch: "feature-x", Status: "active", UpdatedAt: "2026-08-20T00:00:00Z"},
	})
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "list", "web", "--api-url", srv.URL})
	if !strings.Contains(stdout, "-\n") && !strings.Contains(stdout, "\t-") {
		t.Errorf("stdout = %q, want the EPHEMERAL DATABASES column to show -", stdout)
	}
}

func TestRun_AppsPreviewsList_Empty(t *testing.T) {
	var gotPath string
	srv := newListEchoServer(t, &gotPath, []previewEnvironmentResource{})
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "list", "web", "--api-url", srv.URL})
	if !strings.Contains(stdout, "no active preview environments") {
		t.Errorf("stdout = %q, want an empty-state message", stdout)
	}
}

func TestRun_AppsPreviewsTeardown(t *testing.T) {
	var gotMethod, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "teardown", "web", "42", "--api-url", srv.URL})
	if gotMethod != http.MethodPost || gotPath != "/api/v1/apps/web/previews/42/teardown" {
		t.Errorf("request = %s %s, want POST /api/v1/apps/web/previews/42/teardown", gotMethod, gotPath)
	}
	if !strings.Contains(stdout, "torn down") {
		t.Errorf("stdout = %q, want a teardown confirmation", stdout)
	}
}

// A 207 left something behind, so the command must not say the preview is gone.
func TestRun_AppsPreviewsTeardown_PartialIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte("preview teardown partially failed: 1 resource(s) undeleted: web-pr-42-db\n"))
	}))
	defer srv.Close()

	stderr := runCLIExpectAPIError(t, []string{"apps", "previews", "teardown", "web", "42", "--api-url", srv.URL})
	if !strings.Contains(stderr, "not fully removed") || !strings.Contains(stderr, "web-pr-42-db") {
		t.Errorf("stderr = %q, want what is left", stderr)
	}
}

func TestRun_AppsPreviewsList_ShowsStateAndNextStep(t *testing.T) {
	var gotPath string
	srv := newListEchoServer(t, &gotPath, []previewEnvironmentResource{
		{AppName: "web", PRNumber: 42, PreviewAppID: "web-pr-42", Status: "removing", State: "removal_failed", StatusReason: "teardown left 1 resource(s) undeleted: web-pr-42-db"},
		{AppName: "web", PRNumber: 43, PreviewAppID: "web-pr-43", Status: "active", State: "asleep", MailURL: "/apps/web-pr-43-mail"},
	})
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "list", "web", "--api-url", srv.URL})
	for _, want := range []string{"removal failed", "asleep", "undeleted: web-pr-42-db", "apps previews teardown web 42", "/apps/web-pr-43-mail"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout = %q, want %q", stdout, want)
		}
	}
}

func TestRun_AppsPreviewsTeardown_BadPRNumber(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "previews", "teardown", "web", "not-a-number"}, &stdout, &stderr, envMap())
	if got != exitValidation {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitValidation, stdout.String(), stderr.String())
	}
}

func TestRun_AppsPreviewsEnable(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody setPreviewSettingsRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(previewSettingsResource{Enabled: gotBody.Enabled != nil && *gotBody.Enabled})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "enable", "web", "--api-url", srv.URL})
	if gotMethod != http.MethodPut || gotPath != "/api/v1/apps/web/preview-settings" {
		t.Errorf("request = %s %s, want PUT /api/v1/apps/web/preview-settings", gotMethod, gotPath)
	}
	if gotBody.Enabled == nil || !*gotBody.Enabled {
		t.Errorf("request body Enabled = %v, want true", gotBody.Enabled)
	}
	if gotBody.PostPRComments != nil {
		t.Errorf("request body PostPRComments = %v, want nil (untouched)", gotBody.PostPRComments)
	}
	if !strings.Contains(stdout, "enabled") {
		t.Errorf("stdout = %q, want an enabled confirmation", stdout)
	}
}

func TestRun_AppsPreviewsSweep(t *testing.T) {
	var gotMethod, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(sweepPreviewEnvironmentsResult{Swept: 3})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "sweep", "--api-url", srv.URL})
	if gotMethod != http.MethodPost || gotPath != "/api/v1/previews/sweep" {
		t.Errorf("request = %s %s, want POST /api/v1/previews/sweep", gotMethod, gotPath)
	}
	if !strings.Contains(stdout, "swept 3") {
		t.Errorf("stdout = %q, want the swept count reported", stdout)
	}
}

func TestRun_AppsPreviewsDisable(t *testing.T) {
	var gotBody setPreviewSettingsRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(previewSettingsResource{Enabled: gotBody.Enabled != nil && *gotBody.Enabled})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "disable", "web", "--api-url", srv.URL})
	if gotBody.Enabled == nil || *gotBody.Enabled {
		t.Errorf("request body Enabled = %v, want false", gotBody.Enabled)
	}
	if !strings.Contains(stdout, "disabled") {
		t.Errorf("stdout = %q, want a disabled confirmation", stdout)
	}
}

func TestRun_AppsPreviewsPRStatusEnable(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody setPreviewSettingsRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(previewSettingsResource{PostPRComments: gotBody.PostPRComments != nil && *gotBody.PostPRComments})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "pr-status", "enable", "web", "--api-url", srv.URL})
	if gotMethod != http.MethodPut || gotPath != "/api/v1/apps/web/preview-settings" {
		t.Errorf("request = %s %s, want PUT /api/v1/apps/web/preview-settings", gotMethod, gotPath)
	}
	if gotBody.PostPRComments == nil || !*gotBody.PostPRComments {
		t.Errorf("request body PostPRComments = %v, want true", gotBody.PostPRComments)
	}
	if gotBody.Enabled != nil {
		t.Errorf("request body Enabled = %v, want nil (untouched)", gotBody.Enabled)
	}
	if !strings.Contains(stdout, "enabled") {
		t.Errorf("stdout = %q, want an enabled confirmation", stdout)
	}
}

func TestRun_AppsPreviewsPRStatusDisable(t *testing.T) {
	var gotBody setPreviewSettingsRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(previewSettingsResource{PostPRComments: gotBody.PostPRComments != nil && *gotBody.PostPRComments})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "pr-status", "disable", "web", "--api-url", srv.URL})
	if gotBody.PostPRComments == nil || *gotBody.PostPRComments {
		t.Errorf("request body PostPRComments = %v, want false", gotBody.PostPRComments)
	}
	if !strings.Contains(stdout, "disabled") {
		t.Errorf("stdout = %q, want a disabled confirmation", stdout)
	}
}

func TestRun_AppsPreviewsRedeployStopWake(t *testing.T) {
	var gotPaths []string
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPaths = append(gotPaths, r.Method+" "+r.URL.Path)
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"app_name":"web","pr_number":42,"preview_app_id":"web-pr-42","status":"active","stopped":true}`))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "redeploy", "web", "42", "--sha", "abc", "--api-url", srv.URL})
	if !strings.Contains(stdout, "redeploying") || gotBody != `{"sha":"abc"}` {
		t.Errorf("redeploy stdout = %q, body = %q", stdout, gotBody)
	}
	stdout, _ = runCLIExpectOK(t, []string{"apps", "previews", "stop", "web", "42", "--api-url", srv.URL})
	if !strings.Contains(stdout, "stopped") {
		t.Errorf("stop stdout = %q, want stopped", stdout)
	}
	runCLIExpectOK(t, []string{"apps", "previews", "wake", "web", "42", "--api-url", srv.URL})
	want := []string{
		"POST /api/v1/apps/web/previews/42/redeploy",
		"POST /api/v1/apps/web/previews/42/stop",
		"POST /api/v1/apps/web/previews/42/wake",
	}
	if strings.Join(gotPaths, ",") != strings.Join(want, ",") {
		t.Errorf("requests = %v, want %v", gotPaths, want)
	}
}

func TestRun_AppsPreviewsList_ShowsStopReasonOnOneLine(t *testing.T) {
	var gotPath string
	srv := newListEchoServer(t, &gotPath, []previewEnvironmentResource{
		{AppName: "web", PRNumber: 7, PreviewAppID: "web-pr-7", Status: "active", State: "stopped", StatusReason: "stopped by an upgrade:\nredeploy or push a commit"},
	})
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "previews", "list", "web", "--api-url", srv.URL})
	for _, want := range []string{"REASON", "stopped by an upgrade: redeploy or push a commit"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout = %q, want %q", stdout, want)
		}
	}
}
