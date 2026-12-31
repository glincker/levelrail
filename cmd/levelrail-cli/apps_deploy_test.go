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

func TestRun_AppsDeploy(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody deployTriggerRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(appResource{Name: "web", Image: gotBody.Image, Port: 3000})
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "deploy", "web", "--image", "levelrail/web:2", "--api-url", srv.URL, "--json"}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if gotMethod != http.MethodPost || gotPath != "/api/v1/apps/web/deploys" {
		t.Errorf("request = %s %s, want POST /api/v1/apps/web/deploys", gotMethod, gotPath)
	}
	if gotBody.Image != "levelrail/web:2" {
		t.Errorf("request body Image = %q, want levelrail/web:2", gotBody.Image)
	}
	if gotBody.Confirm {
		t.Errorf("request body Confirm = true, want false (not a protected environment)")
	}
}

func TestRun_AppsDeploy_MissingImage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "deploy", "web"}, &stdout, &stderr, envMap())
	if got != exitValidation {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitValidation, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "--image is required") {
		t.Errorf("stderr = %q, want a missing --image validation error", stderr.String())
	}
}

func TestRun_AppsDeploy_NoName(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "deploy", "--image", "levelrail/web:2"}, &stdout, &stderr, envMap())
	if got != exitUsage {
		t.Fatalf("exit = %d, want %d", got, exitUsage)
	}
	if !strings.Contains(stderr.String(), "requires exactly one") {
		t.Errorf("stderr = %q, want a missing-name usage error", stderr.String())
	}
}

func TestRun_AppsDeploy_Help(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "deploy", "-h"}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d", got, exitOK)
	}
	if !strings.Contains(stderr.String(), "apps deploy") {
		t.Errorf("stderr = %q, want usage text", stderr.String())
	}
}

// protectedEnvironmentDeployServer 409s until confirm: true arrives, then succeeds.
func protectedEnvironmentDeployServer(t *testing.T) (*httptest.Server, *int) {
	t.Helper()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		calls++
		var body deployTriggerRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		if !body.Confirm {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"environment \"production\" is protected; set confirm: true to proceed"}`))
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(appResource{Name: "web", Image: body.Image, Port: 3000})
	}))
	return srv, &calls
}

func TestRun_AppsDeploy_ProtectedEnvironment_ConfirmFlagSkipsPrompt(t *testing.T) {
	srv, calls := protectedEnvironmentDeployServer(t)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := runAppsDeploy("levelrail-cli-test", []string{"web", "--image", "levelrail/web:2", "--confirm", "--api-url", srv.URL}, &stdout, &stderr, envMap(), strings.NewReader(""))
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if *calls != 1 {
		t.Errorf("calls = %d, want 1 (no retry needed)", *calls)
	}
}

func TestRun_AppsDeploy_ProtectedEnvironment_YesAliasesSkipPrompt(t *testing.T) {
	for _, flagName := range []string{"--yes", "-y"} {
		srv, calls := protectedEnvironmentDeployServer(t)
		var stdout, stderr bytes.Buffer
		got := runAppsDeploy("levelrail-cli-test", []string{"web", "--image", "levelrail/web:2", flagName, "--api-url", srv.URL}, &stdout, &stderr, envMap(), strings.NewReader(""))
		srv.Close()
		if got != exitOK || *calls != 1 {
			t.Errorf("%s: exit = %d calls = %d, want exit %d and 1 call (stderr=%q)", flagName, got, *calls, exitOK, stderr.String())
		}
	}
}

func TestRun_AppsDeploy_ProtectedEnvironment_InteractivePromptConfirms(t *testing.T) {
	srv, calls := protectedEnvironmentDeployServer(t)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := runAppsDeploy("levelrail-cli-test", []string{"web", "--image", "levelrail/web:2", "--api-url", srv.URL}, &stdout, &stderr, envMap(), strings.NewReader("yes\n"))
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if *calls != 2 {
		t.Errorf("calls = %d, want 2 (blocked, then confirmed retry)", *calls)
	}
	if !strings.Contains(stderr.String(), "protected") {
		t.Errorf("stderr = %q, want the protected-environment prompt", stderr.String())
	}
}

// TestRun_AppsDeploy_ProtectedEnvironment_DeclinedNeverRetries covers
// declining the interactive prompt: the server's original 409 is
// reported, and no second, confirmed call is ever made.
func TestRun_AppsDeploy_ProtectedEnvironment_DeclinedNeverRetries(t *testing.T) {
	srv, calls := protectedEnvironmentDeployServer(t)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := runAppsDeploy("levelrail-cli-test", []string{"web", "--image", "levelrail/web:2", "--api-url", srv.URL}, &stdout, &stderr, envMap(), strings.NewReader("no\n"))
	if got != exitAPIError {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitAPIError, stdout.String(), stderr.String())
	}
	if *calls != 1 {
		t.Errorf("calls = %d, want 1 (declining must not retry)", *calls)
	}
	if !strings.Contains(stderr.String(), "protected") {
		t.Errorf("stderr = %q, want the protected-environment error surfaced", stderr.String())
	}
}

// TestRun_AppsDeploy_ProtectedEnvironment_EOFRefusesCleanly: no
// --confirm and no terminal attached (stdin at EOF) must refuse rather
// than hang, mirroring backups_restore.go's own EOF handling.
func TestRun_AppsDeploy_ProtectedEnvironment_EOFRefusesCleanly(t *testing.T) {
	srv, calls := protectedEnvironmentDeployServer(t)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := runAppsDeploy("levelrail-cli-test", []string{"web", "--image", "levelrail/web:2", "--api-url", srv.URL}, &stdout, &stderr, envMap(), strings.NewReader(""))
	if got != exitValidation {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitValidation, stdout.String(), stderr.String())
	}
	if *calls != 1 {
		t.Errorf("calls = %d, want 1 (EOF must not retry)", *calls)
	}
}

func TestRun_AppsDeployWaitOffersFix(t *testing.T) {
	tests := []struct {
		name               string
		terminal           bool
		extra              []string
		wantCode, wantPort int
		want               string
	}{
		{name: "accepted", terminal: true, wantCode: exitOK, wantPort: 8080, want: "deploy d2: healthy"},
		{name: "no terminal", wantCode: exitDeployNotHealthy, wantPort: 3000, want: "apps diagnose shop --deploy b1 --apply-fix 1 --redeploy"},
		{name: "json", terminal: true, extra: []string{"--json"}, wantCode: exitDeployNotHealthy, wantPort: 3000, want: `"status": "failed"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := appResource{Name: "shop", Port: 3000, Image: "shop:abc"}
			ids := []string{"b0", "b1", "d2"}
			deploys := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
				attempt := func() map[string]any {
					outcome := "healthy"
					if deploys == 1 {
						outcome = "failed"
					}
					return map[string]any{"id": ids[min(deploys, 2)], "image": "shop:abc", "outcome": outcome}
				}
				switch {
				case strings.HasSuffix(r.URL.Path, "/diagnose"):
					reply(apiclient.DiagnosisResource{Causes: []apiclient.DiagnosisCause{{Confidence: "high", Fixes: []apiclient.DiagnosisFix{portFix()}}}})
				case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/deploys"):
					deploys++
					w.WriteHeader(http.StatusAccepted)
					reply(app)
				case strings.HasSuffix(r.URL.Path, "/deploy-attempts"):
					reply([]any{attempt()})
				case strings.Contains(r.URL.Path, "/deploys/"):
					reply(attempt())
				case r.Method == http.MethodPut:
					_ = json.NewDecoder(r.Body).Decode(&app)
					reply(app)
				case r.URL.Path == "/api/v1/apps/shop":
					reply(app)
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			t.Cleanup(srv.Close)
			oldAsks := deployFixAsks
			t.Cleanup(func() { deployFixAsks = oldAsks })
			deployFixAsks = func(_ io.Reader, _, jsonOut bool) bool { return tc.terminal && !jsonOut }

			args := append([]string{"shop", "--image", "shop:abc", "--wait", "--api-url", srv.URL, "--token", "t"}, tc.extra...)
			var out, errb bytes.Buffer
			code := runAppsDeploy("levelrail-cli-test", args, &out, &errb, envMap(), strings.NewReader("y\n"))
			all := out.String() + errb.String()
			if code != tc.wantCode || app.Port != tc.wantPort {
				t.Fatalf("code = %d port = %d, want %d %d\n%s", code, app.Port, tc.wantCode, tc.wantPort, all)
			}
			if !strings.Contains(all, tc.want) {
				t.Errorf("output lacks %q:\n%s", tc.want, all)
			}
			if len(tc.extra) > 0 && !json.Valid(out.Bytes()) {
				t.Errorf("stdout is not one JSON document:\n%s", out.String())
			}
		})
	}
}
