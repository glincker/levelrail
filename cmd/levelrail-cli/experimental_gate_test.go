package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/experimental"
)

// TestMain enables every experimental feature so the rest of the package
// exercises the gated commands; the gate tests narrow it per case.
func TestMain(m *testing.M) {
	if os.Getenv(envFakeControlPlane) == "1" && len(os.Args) == 1 {
		os.Exit(serveFakeControlPlane())
	}
	// Code under test that re-runs this binary with CLI arguments would run the whole suite again,
	// detached and inside the caller's temp HOME, where `go build` leaves a read-only module cache.
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		_, _ = fmt.Fprintf(os.Stderr, "test binary re-run with %q; stub the code that spawns it\n", os.Args[1:])
		os.Exit(exitUsage)
	}
	spawnNamesRefresh = func(string, string) {}
	experimental.Set(experimental.All()...)
	cleanup := isolateSuiteHome()
	code := m.Run()
	cleanup()
	os.Exit(code)
}

// isolateSuiteHome points HOME at an empty dir, so no test reads or pins to the developer's saved logins.
// The Go paths are kept, or tests that build would start from an empty cache.
func isolateSuiteHome() func() {
	realHome, err := os.UserHomeDir()
	cache, cacheErr := os.UserCacheDir()
	dir, dirErr := os.MkdirTemp("", "cli-test-home")
	if err != nil || cacheErr != nil || dirErr != nil {
		_, _ = fmt.Fprintln(os.Stderr, "cannot isolate HOME for tests:", err, cacheErr, dirErr)
		os.Exit(1)
	}
	keep := map[string]string{"GOPATH": filepath.Join(realHome, "go"), "GOCACHE": filepath.Join(cache, "go-build"), "HOME": dir, "USERPROFILE": dir}
	for k, v := range keep {
		if os.Getenv(k) != "" && strings.HasPrefix(k, "GO") {
			continue
		}
		if err := os.Setenv(k, v); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, "cannot isolate HOME for tests:", err)
			os.Exit(1)
		}
	}
	return func() { _ = os.RemoveAll(dir) }
}

// restoreAllExperimental puts back TestMain's all-on baseline; experimental.Reset
// would drop to the empty environment and gate every later test.
func restoreAllExperimental(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { experimental.Set(experimental.All()...) })
}

func TestExperimentalCommandsGated(t *testing.T) {
	tests := []struct {
		args    []string
		feature experimental.Feature
		usage   string
	}{
		{[]string{"models", "list"}, experimental.AIModels, "models list"},
		{[]string{"lb", "show", "web"}, experimental.LoadBalancer, "lb show"},
		{[]string{"apply", "-f", "x.yaml"}, experimental.IaC, "apply -f"},
		{[]string{"diff", "-f", "x.yaml"}, experimental.IaC, ""},
		{[]string{"export"}, experimental.IaC, "export [--project"},
		{[]string{"settings", "ai-assistant", "get"}, experimental.AIChat, "and the BYOK AI assistant"},
		{[]string{"roles", "list"}, experimental.AccessRoles, "roles list|create"},
		{[]string{"users", "role", "set", "u", "r"}, experimental.AccessRoles, "users role set"},
		{[]string{"users", "grants", "get", "u"}, experimental.AccessRoles, "users grants get|set"},
	}
	defer experimental.Set(experimental.All()...)
	for _, tc := range tests {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			experimental.Set()
			var stdout, stderr bytes.Buffer
			code := run("prog", tc.args, &stdout, &stderr, offlineEnv())
			if code != exitUsage {
				t.Fatalf("code = %d, want %d", code, exitUsage)
			}
			if !strings.Contains(stderr.String(), experimental.EnvVar) {
				t.Fatalf("stderr does not name %s: %q", experimental.EnvVar, stderr.String())
			}
			if tc.usage != "" && strings.Contains(rootUsage("prog"), tc.usage) {
				t.Fatalf("help still lists %q while off", tc.usage)
			}
			experimental.Set(tc.feature)
			if tc.usage != "" && !strings.Contains(rootUsage("prog"), tc.usage) {
				t.Fatalf("help hides %q while on", tc.usage)
			}
			if rejectDisabledExperimental("prog", tc.args, &stderr) {
				t.Fatal("rejected while on")
			}
		})
	}
}

func TestDataExportCommandsNotGatedByIaC(t *testing.T) {
	defer experimental.Set(experimental.All()...)
	experimental.Set()
	for _, args := range [][]string{{"export", "destinations", "list"}, {"export", "audit"}} {
		var stderr bytes.Buffer
		if rejectDisabledExperimental("prog", args, &stderr) {
			t.Errorf("%v rejected while iac is off: %q", args, stderr.String())
		}
	}
}

func scopedTokenServer(t *testing.T, precheckStatus int, body string) *httptest.Server {
	t.Helper()
	stack := (&stackFake{t: t, plan: pendingPlan()}).handler()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/settings/beta-features" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(precheckStatus)
			_, _ = w.Write([]byte(body))
			return
		}
		stack.ServeHTTP(w, r)
	}))
}

func TestExperimentalGate_ForbiddenPrecheckProceeds(t *testing.T) {
	restoreAllExperimental(t)
	experimental.Set()
	srv := scopedTokenServer(t, http.StatusForbidden, `{"error":"forbidden"}`)
	defer srv.Close()
	dir := composeStackDir(t)
	env := map[string]string{apiclient.EnvAPIToken: "stack-token", apiclient.EnvAPIURL: srv.URL}
	code, out, errOut := runIaC([]string{"stack", "plan", "shop", "-f", dir, "--api-url", srv.URL}, env)
	if code != exitOK {
		t.Fatalf("exit = %d\n%s\n%s", code, out, errOut)
	}
}

func TestExperimentalGate_DisabledPrecheckStillRefuses(t *testing.T) {
	restoreAllExperimental(t)
	experimental.Set()
	srv := scopedTokenServer(t, http.StatusOK, `[{"id":"iac","enabled":false}]`)
	defer srv.Close()
	dir := composeStackDir(t)
	env := map[string]string{apiclient.EnvAPIToken: "tok", apiclient.EnvAPIURL: srv.URL}
	code, _, errOut := runIaC([]string{"stack", "plan", "shop", "-f", dir}, env)
	if code != exitUsage || !strings.Contains(errOut, experimental.EnvVar) {
		t.Fatalf("exit = %d, stderr = %q", code, errOut)
	}
}
