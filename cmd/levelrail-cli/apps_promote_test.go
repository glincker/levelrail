package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_AppsPromote_Preview(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(promotePreviewResource{
			SourceApp:   "web-staging",
			TargetApp:   "web-prod",
			Environment: environmentResource{ID: "env_prod", Name: "production"},
			From:        promotePreviewSide{AppName: "web-staging", Image: "levelrail/web:2"},
			To:          promotePreviewSide{AppName: "web-prod", Image: "levelrail/web:1"},
			Changes: []deployCompareField{
				{Field: "image", From: "levelrail/web:1", To: "levelrail/web:2"},
			},
			UnsnapshottedFields: []string{"env", "resources"},
			Note:                "only the image tag is compared",
		})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "promote", "web-staging", "--to", "env_prod", "--preview", "--api-url", srv.URL})
	if gotPath != "/api/v1/apps/web-staging/promote/preview?to=env_prod" {
		t.Errorf("path = %q, want to query param, no mutation call", gotPath)
	}
	if !strings.Contains(stdout, "web-staging") || !strings.Contains(stdout, "web-prod") {
		t.Errorf("stdout = %q, want both app names", stdout)
	}
	if !strings.Contains(stdout, "left untouched") {
		t.Errorf("stdout = %q, want the untouched-fields line", stdout)
	}
}

func TestRun_AppsPromote_PreviewWithTarget(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(promotePreviewResource{
			SourceApp: "web-staging", TargetApp: "web-prod",
			Environment:         environmentResource{ID: "env_prod", Name: "production"},
			From:                promotePreviewSide{AppName: "web-staging", Image: "levelrail/web:2"},
			To:                  promotePreviewSide{AppName: "web-prod", Image: "levelrail/web:2"},
			UnsnapshottedFields: []string{"env"},
			Note:                "only the image tag is compared",
		})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "promote", "web-staging", "--to", "env_prod", "--target", "web-prod", "--dry-run", "--api-url", srv.URL})
	if gotPath != "/api/v1/apps/web-staging/promote/preview?target=web-prod&to=env_prod" {
		t.Errorf("path = %q, want target and to query params", gotPath)
	}
	if !strings.Contains(stdout, "no change") {
		t.Errorf("stdout = %q, want the no-op change note when images already match", stdout)
	}
}

func TestRun_AppsPromote_Apply(t *testing.T) {
	var gotPath, gotMethod string
	var gotBody promoteAppRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.RequestURI()
		gotMethod = r.Method
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(appResource{Name: "web-prod", Image: "levelrail/web:2", Port: 3000})
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "promote", "web-staging", "--to", "env_prod", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if gotMethod != http.MethodPost || gotPath != "/api/v1/apps/web-staging/promote" {
		t.Errorf("method/path = %s %s, want POST /api/v1/apps/web-staging/promote", gotMethod, gotPath)
	}
	if gotBody.To != "env_prod" || gotBody.Target != "" {
		t.Errorf("request body = %+v, want To=env_prod Target=\"\"", gotBody)
	}
	if !strings.Contains(stdout.String(), "web-prod") {
		t.Errorf("stdout = %q, want the promoted app", stdout.String())
	}
	if !strings.Contains(stderr.String(), "promoted") {
		t.Errorf("stderr = %q, want a promotion confirmation", stderr.String())
	}
}

// protectedEnvironmentPromoteServer mirrors
// protectedEnvironmentDeployServer (apps_deploy_test.go) for the promote
// endpoint's own request/response shape.
func protectedEnvironmentPromoteServer(t *testing.T) (*httptest.Server, *int) {
	t.Helper()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body promoteAppRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		if !body.Confirm {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"environment \"production\" is protected; set confirm: true to proceed"}`))
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(appResource{Name: "web-prod", Image: "levelrail/web:2", Port: 3000})
	}))
	return srv, &calls
}

func TestRun_AppsPromote_ProtectedEnvironment_InteractivePromptConfirms(t *testing.T) {
	srv, calls := protectedEnvironmentPromoteServer(t)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := runAppsPromote("levelrail-cli-test", []string{"web-staging", "--to", "env_prod", "--api-url", srv.URL}, &stdout, &stderr, envMap(), strings.NewReader("yes\n"))
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if *calls != 2 {
		t.Errorf("calls = %d, want 2 (blocked, then confirmed retry)", *calls)
	}
}

func TestRun_AppsPromote_ProtectedEnvironment_ConfirmFlagSkipsPrompt(t *testing.T) {
	srv, calls := protectedEnvironmentPromoteServer(t)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := runAppsPromote("levelrail-cli-test", []string{"web-staging", "--to", "env_prod", "--confirm", "--api-url", srv.URL}, &stdout, &stderr, envMap(), strings.NewReader(""))
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if *calls != 1 {
		t.Errorf("calls = %d, want 1 (no retry needed)", *calls)
	}
}

func TestRun_AppsPromote_MissingTo(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "promote", "web-staging"}, &stdout, &stderr, envMap())
	if got != exitValidation {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitValidation, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "--to is required") {
		t.Errorf("stderr = %q, want a missing --to validation error", stderr.String())
	}
}

func TestRun_AppsPromote_NoName(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "promote", "--to", "env_prod"}, &stdout, &stderr, envMap())
	if got != exitUsage {
		t.Fatalf("exit = %d, want %d", got, exitUsage)
	}
	if !strings.Contains(stderr.String(), "requires exactly one") {
		t.Errorf("stderr = %q, want a missing-name usage error", stderr.String())
	}
}

func TestRun_AppsPromote_APIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"multiple apps tagged with environment env_prod in this project"}`))
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "promote", "web-staging", "--to", "env_prod", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got != exitAPIError {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitAPIError, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "multiple apps tagged") {
		t.Errorf("stderr = %q, want the server's disambiguation error", stderr.String())
	}
}

func TestRun_AppsPromote_WaitFailedRollout(t *testing.T) {
	old := waitPollInterval
	waitPollInterval = time.Millisecond
	defer func() { waitPollInterval = old }()
	promoted := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/promote/preview"):
			_ = json.NewEncoder(w).Encode(promotePreviewResource{TargetApp: "web-prod"})
		case strings.HasSuffix(r.URL.Path, "/promote"):
			promoted = true
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]string{"name": "web-prod"})
		case strings.HasSuffix(r.URL.Path, "/deploy-attempts") && promoted:
			_ = json.NewEncoder(w).Encode([]map[string]string{{"id": "att_2", "status": "failed"}})
		default:
			_ = json.NewEncoder(w).Encode([]map[string]string{})
		}
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "promote", "web-staging", "--to", "env_prod", "--wait", "--timeout", "5s", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got != exitDeployFailed {
		t.Fatalf("exit = %d, want %d (stderr=%q)", got, exitDeployFailed, stderr.String())
	}
}

func TestRun_AppsPromote_Help(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "promote", "-h"}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d", got, exitOK)
	}
	if !strings.Contains(stderr.String(), "apps promote") {
		t.Errorf("stderr = %q, want usage text", stderr.String())
	}
}

func TestRun_AppsPromote_PreviewShowsVulnerabilities(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(promotePreviewResource{
			SourceApp: "web-staging", TargetApp: "web-prod",
			Vulnerabilities: &apiclient.PromoteVuln{Counts: apiclient.VulnCounts{Critical: 2, Low: 1}, Fixable: 2, Threshold: "high", Blocked: true},
		})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "promote", "web-staging", "--to", "env_prod", "--preview", "--api-url", srv.URL})
	if !strings.Contains(stdout, "vulnerabilities: 2 critical, 0 high") || !strings.Contains(stdout, "above the high gate (use --force") {
		t.Errorf("stdout = %q, want the severity counts and the gate hint", stdout)
	}
}

func TestPromoteVulnLine_Held(t *testing.T) {
	line := promoteVulnLine(apiclient.PromoteVuln{Counts: apiclient.VulnCounts{Critical: 1}, Threshold: "critical", Held: true})
	if !strings.Contains(line, "held for the approvers") || strings.Contains(line, "--force") {
		t.Errorf("line = %q, want the hold wording and no force hint", line)
	}
}

func TestRun_PromoteAtSchedulesInsteadOfPromoting(t *testing.T) {
	var body map[string]any
	posts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posts++
		body = nil
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		if strings.HasPrefix(r.URL.Path, "/api/v1/projects/") {
			_, _ = w.Write([]byte(`{"project_id":"p","batch_id":"b1","scheduled":1,"apps":[{"source_app":"web-staging","target_app":"web-prod","status":"scheduled","scheduled_deploy_id":"sdep_1"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"scheduled":{"id":"sdep_1","service_name":"web-prod","kind":"promote","image":"web:2","source_app":"web-staging","run_at":"2099-01-01T03:00:00Z","status":"pending"}}`))
	}))
	defer srv.Close()
	const at = "2099-01-01T03:00:00Z"
	for name, base := range map[string][]string{
		"app":         {"apps", "promote", "web-staging", "--to", "env_prod", "--api-url", srv.URL},
		"environment": {"environments", "promote", "p", "--from", "e1", "--to", "e2", "--api-url", srv.URL},
	} {
		posts = 0
		stdout, _ := runCLIExpectOK(t, append(base, "--at", at))
		if posts != 1 || body["run_at"] != at {
			t.Errorf("%s: posts = %d, run_at = %v", name, posts, body["run_at"])
		}
		if !strings.Contains(stdout, "apps schedule cancel web-prod sdep_1") {
			t.Errorf("%s: stdout = %q, want the cancel command", name, stdout)
		}
		for _, extra := range [][]string{{"--at", at, "--wait"}, {"--at", at, "--force"}, {"--at", at, "--preview"}, {"--at", "soon"}} {
			posts = 0
			if code, _, _ := runIaC(append(append([]string{}, base...), append(extra, "--token", "t")...), nil); code == exitOK || posts != 0 {
				t.Errorf("%s %v: code = %d, posts = %d; want a usage error and no request", name, extra, code, posts)
			}
		}
	}
}

func TestRun_AppsPromoteIdempotencyKeyFollowsFlags(t *testing.T) {
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		_, _ = io.WriteString(w, `{"name":"web-prod","image":"web:2"}`)
	}))
	defer srv.Close()

	base := []string{"apps", "promote", "web", "--to", "env_production", "--api-url", srv.URL}
	variants := [][]string{nil, {"--force"}, {"--include-env"}, {"--confirm"}, {"--override-soak"}, {"--release", "rel_1"}}
	for _, extra := range variants {
		if code, out, errOut := runIaC(append(append([]string{}, base...), append(extra, "--token", "t")...), map[string]string{"CI_PIPELINE_ID": "7"}); code != exitOK {
			t.Fatalf("exit = %d (%q %q)", code, out, errOut)
		}
	}
	seen := map[string]bool{}
	for _, k := range keys {
		seen[k] = true
	}
	if len(keys) != len(variants) || len(seen) != len(variants) {
		t.Fatalf("keys = %v, want one distinct key per flag set", keys)
	}
}

func TestRun_IdempotencyKeysFollowFlags(t *testing.T) {
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if k := r.Header.Get("Idempotency-Key"); k != "" {
			keys = append(keys, k)
		}
		_, _ = io.WriteString(w, `{}`)
	}))
	defer srv.Close()

	cases := map[string]struct {
		base     []string
		variants [][]string
	}{
		"environments promote": {
			base:     []string{"environments", "promote", "prj_1", "--from", "env_a", "--to", "env_b"},
			variants: [][]string{nil, {"--force"}, {"--include-env"}, {"--confirm"}},
		},
		"environments undo-promotion": {
			base:     []string{"environments", "undo-promotion", "env_b", "prm_1"},
			variants: [][]string{nil, {"--confirm"}},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			keys = nil
			for _, extra := range tc.variants {
				args := append(append(append([]string{}, tc.base...), "--api-url", srv.URL, "--token", "t"), extra...)
				if code, out, errOut := runIaC(args, map[string]string{"CI_PIPELINE_ID": "7"}); code != exitOK {
					t.Fatalf("exit = %d (%q %q)", code, out, errOut)
				}
			}
			seen := map[string]bool{}
			for _, k := range keys {
				seen[k] = true
			}
			if len(keys) != len(tc.variants) || len(seen) != len(tc.variants) {
				t.Fatalf("keys = %v, want one distinct key per flag set", keys)
			}
		})
	}
}

func TestStackRequestDigestFollowsFlags(t *testing.T) {
	base := apiclient.StackRequest{Secrets: map[string]string{"TOKEN": "s3cret-value"}}
	forced := base
	forced.ContinueOnError = true
	if stackRequestDigest(base) == stackRequestDigest(forced) {
		t.Fatal("digest ignores --continue-on-error")
	}
	if strings.Contains(stackRequestDigest(base), "s3cret-value") {
		t.Fatal("digest carries a secret value")
	}
}
