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

// TestRun_AppsRollback checks the wire request matches a deploy's, since rollback posts to /deploys too.
func TestRun_AppsRollback(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody deployTriggerRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		gotMethod = r.Method
		gotPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(appResource{Name: "web", Image: gotBody.Image, Port: 3000})
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "rollback", "web", "--image", "levelrail/web:old", "--api-url", srv.URL, "--json"}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if gotMethod != http.MethodPost {
		t.Errorf("method = %q, want POST", gotMethod)
	}
	if gotPath != "/api/v1/apps/web/deploys" {
		t.Errorf("path = %q, want /api/v1/apps/web/deploys (the same endpoint apps deploy uses)", gotPath)
	}
	if gotBody.Image != "levelrail/web:old" {
		t.Errorf("request body Image = %q, want %q", gotBody.Image, "levelrail/web:old")
	}
	if !strings.Contains(stdout.String(), `"image": "levelrail/web:old"`) {
		t.Errorf("stdout = %q, want the rolled-back app as JSON", stdout.String())
	}
}

func TestRun_AppsRollback_Human(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(appResource{Name: "web", Image: "levelrail/web:old", Port: 3000})
	}))
	defer srv.Close()

	stdout, stderr := runCLIExpectOK(t, []string{"apps", "rollback", "web", "--image", "levelrail/web:old", "--api-url", srv.URL})
	if !strings.Contains(stdout, "name:     web") {
		t.Errorf("stdout = %q, want the human app summary", stdout)
	}
	if !strings.Contains(strings.ToLower(stderr), "roll") {
		t.Errorf("stderr = %q, want a rollback-framed diagnostic message", stderr)
	}
}

func TestRun_AppsRollback_MissingImage(t *testing.T) {
	srv := routeServer(t, map[string]any{
		"GET /api/v1/apps/web":                 appResource{Name: "web", Image: "x:1"},
		"GET /api/v1/apps/web/deploy-attempts": []deployAttemptResource{},
	}, nil)
	stderr := runCLIExpectValidationError(t, cliArgs(srv, "apps", "rollback", "web"))
	if !strings.Contains(stderr, "no earlier successful deploy") {
		t.Errorf("stderr = %q, want a no previous deploy error", stderr)
	}
}

func TestRun_AppsRollback_NoName(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "rollback", "--image", "levelrail/web:old"}, &stdout, &stderr, envMap())
	if got != exitUsage {
		t.Fatalf("exit = %d, want %d", got, exitUsage)
	}
	if !strings.Contains(stderr.String(), "requires exactly one") {
		t.Errorf("stderr = %q, want a missing-name usage error", stderr.String())
	}
}

func TestRun_AppsRollback_APIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"app not found"}`))
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "rollback", "ghost", "--image", "levelrail/web:old", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got != exitAPIError {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitAPIError, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "app not found") {
		t.Errorf("stderr = %q, want the server's error message", stderr.String())
	}
}

func TestRun_AppsRollback_ProtectedEnvironment_InteractivePromptConfirms(t *testing.T) {
	srv, calls := protectedEnvironmentDeployServer(t)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := runAppsRollback("levelrail-cli-test", []string{"web", "--image", "levelrail/web:old", "--api-url", srv.URL}, &stdout, &stderr, envMap(), strings.NewReader("yes\n"))
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if *calls != 2 {
		t.Errorf("calls = %d, want 2 (blocked, then confirmed retry)", *calls)
	}
}

func TestRun_AppsRollback_ProtectedEnvironment_ConfirmFlagSkipsPrompt(t *testing.T) {
	srv, calls := protectedEnvironmentDeployServer(t)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := runAppsRollback("levelrail-cli-test", []string{"web", "--image", "levelrail/web:old", "--confirm", "--api-url", srv.URL}, &stdout, &stderr, envMap(), strings.NewReader(""))
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if *calls != 1 {
		t.Errorf("calls = %d, want 1 (no retry needed)", *calls)
	}
}

func TestRun_AppsRollback_Help(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "rollback", "-h"}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d", got, exitOK)
	}
	if !strings.Contains(stderr.String(), "apps rollback") {
		t.Errorf("stderr = %q, want usage text", stderr.String())
	}
}

func TestRun_AppsRollback_KnownImagesOnly(t *testing.T) {
	tests := []struct {
		name       string
		images     string
		image      string
		wantExit   int
		wantDeploy bool
		wantStderr string
	}{
		{"known tag", `[{"tag":"shop/web:aaa"},{"tag":"shop/web:bbb"}]`, "shop/web:bbb", exitOK, true, ""},
		{"known tag pinned by digest", `[{"tag":"shop/web:aaa"}]`, "shop/web:aaa@sha256:abc", exitOK, true, ""},
		{"typo in same repo is refused", `[{"tag":"shop/web:aaa"}]`, "shop/web:doesnotexist", exitValidation, false, "apps deploys rollback-to web"},
		{"other repo is let through", `[{"tag":"shop/web:aaa"}]`, "registry.example.com/shop/web:old", exitOK, true, ""},
		{"registry port repo compared without tag", `[{"tag":"host:5000/web:aaa"}]`, "host:5000/web:zzz", exitValidation, false, "host:5000/web:aaa"},
		{"no local images is let through", `[]`, "shop/web:old", exitOK, true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deployed := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodGet {
					_, _ = w.Write([]byte(tt.images))
					return
				}
				deployed = true
				_ = json.NewEncoder(w).Encode(appResource{Name: "web", Image: tt.image, Port: 3000})
			}))
			defer srv.Close()

			var stdout, stderr bytes.Buffer
			got := run("levelrail-cli-test", []string{"apps", "rollback", "web", "--image", tt.image, "--api-url", srv.URL}, &stdout, &stderr, envMap())
			if got != tt.wantExit {
				t.Fatalf("exit = %d, want %d (stderr=%q)", got, tt.wantExit, stderr.String())
			}
			if deployed != tt.wantDeploy {
				t.Errorf("deploy sent = %v, want %v", deployed, tt.wantDeploy)
			}
			if tt.wantStderr != "" && !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}

// Digest-only deploys of one repo share an unpinned form, so rollback must tell them apart by digest.
func TestRun_AppsRollback_DigestOnlyDeploysPickPreviousDigest(t *testing.T) {
	t0 := time.Now()
	bodies := map[string][]byte{}
	srv := routeServer(t, map[string]any{
		"GET /api/v1/apps/web": appResource{Name: "web", Image: "r/web@sha256:bbb", Port: 80},
		"GET /api/v1/apps/web/deploy-attempts": []deployAttemptResource{
			{ID: "2", Image: "r/web", ImageDigest: "sha256:bbb", Status: "succeeded", StartedAt: t0},
			{ID: "1", Image: "r/web", ImageDigest: "sha256:aaa", Status: "succeeded", StartedAt: t0.Add(-time.Minute)},
		},
		"POST /api/v1/apps/web/deploys": appResource{Name: "web", Image: "r/web@sha256:aaa"},
	}, bodies)
	runCLIExpectOK(t, cliArgs(srv, "rollback", "web"))
	if !strings.Contains(string(bodies["POST /api/v1/apps/web/deploys"]), "r/web@sha256:aaa") {
		t.Errorf("deploy body = %s, want the previous digest", bodies["POST /api/v1/apps/web/deploys"])
	}
}

// A rebuild of the same commit shares the image tag, so the message must not claim there is no history.
func TestRun_AppsRollback_RebuildOfSameImageSaysSo(t *testing.T) {
	t0 := time.Now()
	srv := routeServer(t, map[string]any{
		"GET /api/v1/apps/web": appResource{Name: "web", Image: "r/web:abc123"},
		"GET /api/v1/apps/web/deploy-attempts": []deployAttemptResource{
			{ID: "2", Image: "r/web:abc123", Status: "succeeded", StartedAt: t0},
			{ID: "1", Image: "r/web:abc123", Status: "succeeded", StartedAt: t0.Add(-time.Minute)},
		},
	}, nil)
	stderr := runCLIExpectValidationError(t, cliArgs(srv, "apps", "rollback", "web"))
	if !strings.Contains(stderr, "runs the same image") || strings.Contains(stderr, "no earlier successful deploy") {
		t.Errorf("stderr = %q, want the same-image message", stderr)
	}
}

func TestRollbackOnTerminalShowsDiffAndAsks(t *testing.T) {
	old := rollbackPrompts
	rollbackPrompts = func(io.Reader) bool { return true }
	t.Cleanup(func() { rollbackPrompts = old })

	for _, tc := range []struct {
		name, answer string
		args         []string
		wantDeploy   bool
		wantAsk      bool
	}{
		{"no answer cancels", "\n", nil, false, true},
		{"y goes ahead", "y\n", nil, true, true},
		{"--yes is not asked", "", []string{"--yes"}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bodies := map[string][]byte{}
			srv := routeServer(t, map[string]any{
				"GET /api/v1/apps/web":                 appResource{Name: "web", Image: "r/web:c2"},
				"GET /api/v1/apps/web/deploys/compare": apiclient.DeployCompareResource{Changes: []apiclient.DeployCompareField{{Field: "image", From: "r/web:c2", To: "r/web:c1"}}},
				"POST /api/v1/apps/web/deploys":        appResource{Name: "web", Image: "r/web:c1"},
			}, bodies)
			var out, errb bytes.Buffer
			args := append(cliArgs(srv, "web", "--image", "r/web:c1"), tc.args...)
			code := runAppsRollback("lr", args, &out, &errb, envMap(), strings.NewReader(tc.answer))
			if _, sent := bodies["POST /api/v1/apps/web/deploys"]; sent != tc.wantDeploy || (code == exitOK) != tc.wantDeploy {
				t.Errorf("sent = %v, exit = %d, want deploy %v\n%s", sent, code, tc.wantDeploy, errb.String())
			}
			if asked := strings.Contains(errb.String(), "[y/N]") && strings.Contains(errb.String(), "r/web:c2"); asked != tc.wantAsk {
				t.Errorf("asked = %v, want %v\n%s", asked, tc.wantAsk, errb.String())
			}
		})
	}
}

func TestAppsRollbackSchemaWarning(t *testing.T) {
	srv := routeServer(t, map[string]any{
		"GET /api/v1/apps/web": appResource{Name: "web", Image: "levelrail/web:new"},
		"GET /api/v1/apps/web/deploy-attempts": []deployAttemptResource{
			{ID: "d1", Image: "levelrail/web:old", Status: "succeeded"},
		},
		"POST /api/v1/apps/web/deploys/d1/rollback-data/refresh": apiclient.RollbackData{Verdict: "breaking", Databases: []apiclient.RollbackDataDatabase{{
			Name: "pg", Verdict: "breaking",
			Reasons: []apiclient.RollbackDataReason{{Object: "column", Table: "orders", Name: "total", Change: "removed"}},
		}}},
		"POST /api/v1/apps/web/deploys": appResource{Name: "web", Image: "levelrail/web:old"},
	}, nil)
	args := func(extra ...string) []string {
		return cliArgs(srv, append([]string{"apps", "rollback", "web", "--image", "levelrail/web:old"}, extra...)...)
	}

	_, stderr := runCLIExpectOK(t, args())
	if !strings.Contains(stderr, "column orders.total was removed") {
		t.Errorf("stderr = %q, want the breaking change as a warning", stderr)
	}
	if stderr := runCLIExpectValidationError(t, args("--data-check")); !strings.Contains(stderr, "--accept-schema-risk") {
		t.Errorf("stderr = %q, want the flag that accepts the risk", stderr)
	}
	runCLIExpectOK(t, args("--data-check", "--accept-schema-risk"))
}

func TestAppsRollbackDataCheckRefusesWhatItCannotCheck(t *testing.T) {
	srv := routeServer(t, map[string]any{
		"GET /api/v1/apps/web": appResource{Name: "web", Image: "levelrail/web:new"},
		"GET /api/v1/apps/web/deploy-attempts": []deployAttemptResource{
			{ID: "d1", Image: "levelrail/web:old", Status: "succeeded"},
		},
		"POST /api/v1/apps/web/deploys": appResource{Name: "web", Image: "levelrail/web:old"},
	}, nil)
	args := func(extra ...string) []string {
		return cliArgs(srv, append([]string{"apps", "rollback", "web", "--image", "levelrail/web:old"}, extra...)...)
	}

	runCLIExpectOK(t, args())
	if stderr := runCLIExpectValidationError(t, args("--data-check")); !strings.Contains(stderr, "the check failed") {
		t.Errorf("stderr = %q, want the reason the check failed", stderr)
	}
	runCLIExpectOK(t, args("--data-check", "--accept-schema-risk"))
}

func TestAppsRollbackDataCheckFallsBackWithoutWrite(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var out any
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/apps/web":
			out = appResource{Name: "web", Image: "levelrail/web:new"}
		case "GET /api/v1/apps/web/deploy-attempts":
			out = []deployAttemptResource{{ID: "d1", Image: "levelrail/web:old", Status: "succeeded"}}
		case "GET /api/v1/apps/web/deploys/d1/rollback-data":
			out = apiclient.RollbackData{Verdict: "breaking", Databases: []apiclient.RollbackDataDatabase{{Name: "pg", Verdict: "breaking"}}}
		default:
			w.WriteHeader(http.StatusForbidden)
			out = map[string]string{"error": "forbidden"}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)

	stderr := runCLIExpectValidationError(t, cliArgs(srv, "apps", "rollback", "web", "--image", "levelrail/web:old", "--data-check"))
	if !strings.Contains(stderr, "database pg: the older release may break") {
		t.Errorf("stderr = %q, want the last stored check", stderr)
	}
}
