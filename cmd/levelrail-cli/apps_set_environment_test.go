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

func TestRun_AppsSetEnvironment(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody setAppEnvironmentRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(appResource{Name: "web", EnvironmentID: gotBody.EnvironmentID})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "set-environment", "web", "env_1", "--api-url", srv.URL})
	if gotMethod != http.MethodPut || gotPath != "/api/v1/apps/web/environment" {
		t.Errorf("request = %s %s, want PUT /api/v1/apps/web/environment", gotMethod, gotPath)
	}
	if gotBody.EnvironmentID != "env_1" {
		t.Errorf("request body EnvironmentID = %q, want env_1", gotBody.EnvironmentID)
	}
	if !strings.Contains(stdout, `app "web" tagged with environment "env_1"`) {
		t.Errorf("stdout = %q, want a tagging confirmation", stdout)
	}
}

func TestRun_AppsSetEnvironment_MissingArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "set-environment", "web"}, &stdout, &stderr, envMap())
	if got != exitUsage {
		t.Fatalf("exit = %d, want %d (stderr=%q)", got, exitUsage, stderr.String())
	}
	if !strings.Contains(stderr.String(), "requires an app name and an environment id") {
		t.Errorf("stderr = %q, want a missing-args usage error", stderr.String())
	}
}

func TestRun_AppsClearEnvironment(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody setAppEnvironmentRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(appResource{Name: "web"})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "clear-environment", "web", "--api-url", srv.URL})
	if gotMethod != http.MethodPut || gotPath != "/api/v1/apps/web/environment" {
		t.Errorf("request = %s %s, want PUT /api/v1/apps/web/environment", gotMethod, gotPath)
	}
	if gotBody.EnvironmentID != "" {
		t.Errorf("request body EnvironmentID = %q, want empty", gotBody.EnvironmentID)
	}
	if !strings.Contains(stdout, `app "web" untagged from its environment`) {
		t.Errorf("stdout = %q, want an untagging confirmation", stdout)
	}
}

func TestRun_AppsClearEnvironment_NoName(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "clear-environment"}, &stdout, &stderr, envMap())
	if got != exitUsage {
		t.Fatalf("exit = %d, want %d (stderr=%q)", got, exitUsage, stderr.String())
	}
	if !strings.Contains(stderr.String(), "requires exactly one") {
		t.Errorf("stderr = %q, want a missing app name usage error", stderr.String())
	}
}

func protectedSetEnvironmentServer(t *testing.T) (*httptest.Server, *int) {
	t.Helper()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body setAppEnvironmentRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		if !body.Confirm {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"environment \"production\" is protected; set confirm: true to proceed"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(appResource{Name: "web", EnvironmentID: body.EnvironmentID})
	}))
	return srv, &calls
}

func TestRun_AppsSetEnvironment_ProtectedPromptConfirms(t *testing.T) {
	srv, calls := protectedSetEnvironmentServer(t)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := runAppsSetEnvironment("levelrail-cli-test", []string{"web", "env_prod", "--api-url", srv.URL}, &stdout, &stderr, envMap(), strings.NewReader("yes\n"))
	if got != exitOK || *calls != 2 {
		t.Fatalf("exit = %d calls = %d, want ok after a blocked and a confirmed call (stderr=%q)", got, *calls, stderr.String())
	}
}

func TestRun_AppsSetEnvironment_ProtectedConfirmFlagAndFailClosed(t *testing.T) {
	srv, calls := protectedSetEnvironmentServer(t)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := runAppsSetEnvironment("levelrail-cli-test", []string{"web", "env_prod", "--yes", "--api-url", srv.URL}, &stdout, &stderr, envMap(), strings.NewReader(""))
	if got != exitOK || *calls != 1 {
		t.Fatalf("flag: exit = %d calls = %d, want one confirmed call", got, *calls)
	}
	*calls = 0
	stdout.Reset()
	stderr.Reset()
	got = runAppsSetEnvironment("levelrail-cli-test", []string{"web", "env_prod", "--api-url", srv.URL}, &stdout, &stderr, envMap(), strings.NewReader(""))
	if got == exitOK || *calls != 1 {
		t.Fatalf("no terminal: exit = %d calls = %d, want a refusal after one call", got, *calls)
	}
}

func TestRun_AppsClearEnvironmentConfirm(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"confirm":true`) {
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":"this environment is protected, set confirm to proceed"}`)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"pending_approval":{"id":"dap_9"}}`)
	}))
	defer srv.Close()

	for _, flagName := range []string{"--confirm", "--yes"} {
		stdout, _ := runCLIExpectOK(t, []string{"apps", "clear-environment", "web", flagName, "--api-url", srv.URL})
		if !strings.Contains(stdout, "dap_9") || strings.Contains(stdout, "untagged") {
			t.Errorf("%s stdout = %q", flagName, stdout)
		}
	}
}
