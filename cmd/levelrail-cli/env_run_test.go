package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	runPlainValue  = "plain-fake-value-1"
	runSecretValue = "secret-fake-value-2"
)

// TestEnvRunHelperProcess is the child: it reports its environment as KEY=VALUE lines
// on stdout and exits with the code asked for. It does nothing in a normal test run.
func TestEnvRunHelperProcess(_ *testing.T) {
	if os.Getenv("ENVRUN_HELPER") != "1" {
		return
	}
	for _, kv := range os.Environ() {
		_, _ = os.Stdout.WriteString("ENV " + kv + "\n")
	}
	for _, a := range os.Args {
		if strings.Contains(a, runPlainValue) || strings.Contains(a, runSecretValue) {
			_, _ = os.Stdout.WriteString("ARGV-LEAK\n")
		}
	}
	if os.Getenv("ENVRUN_EXIT") == "7" {
		os.Exit(7)
	}
	os.Exit(0)
}

func fakeRunServer(t *testing.T, env map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/apps/web":
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "web", "image": "img", "port": 80, "env": env, "secret_env": []string{"DB_PASSWORD"}})
		case r.URL.Path == "/api/v1/apps/web/secrets":
			_, _ = w.Write([]byte(`[{"key":"DB_PASSWORD"}]`))
		case r.URL.Path == "/api/v1/apps/web/env/export":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("PORT=80\nDB_PASSWORD=" + runSecretValue + "\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func envRunSetup(t *testing.T, extra map[string]string) *httptest.Server {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	env := map[string]string{"PORT": "80", "PLAIN_KEY": runPlainValue, "ENVRUN_HELPER": "1", "DB_PASSWORD": apiclient.MaskedEnvValue}
	for k, v := range extra {
		env[k] = v
	}
	prev := envRunParentEnv
	envRunParentEnv = func() []string {
		return []string{"PATH=/usr/bin", "HOME=/home/x", "LC_ALL=C", "LEVELRAIL_API_TOKEN=cli-fake-token", "APP_API_URL=http://cli.example",
			"MY_API_KEY=parent-fake-key", "EDITOR=vi"}
	}
	t.Cleanup(func() { envRunParentEnv = prev })
	return fakeRunServer(t, env)
}

func runEnvRunCLI(t *testing.T, srv *httptest.Server, flags []string) (int, string, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"env", "run", "web", "--api-url", srv.URL, "--token", "fake"}
	args = append(args, flags...)
	args = append(args, "--", exe, "-test.run=TestEnvRunHelperProcess")
	var out, errb bytes.Buffer
	code := run("lrtest", args, &out, &errb, envMap())
	return code, out.String(), errb.String()
}

func TestEnvRun_ChildGetsPlainKeys(t *testing.T) {
	srv := envRunSetup(t, nil)
	code, out, errs := runEnvRunCLI(t, srv, nil)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	for _, want := range []string{"ENV PLAIN_KEY=" + runPlainValue, "ENV PORT=80", "ENV PATH=/usr/bin"} {
		if !strings.Contains(out, want) {
			t.Errorf("child env missing %q", want)
		}
	}
}

func TestEnvRun_SecretsWithheldByDefault(t *testing.T) {
	srv := envRunSetup(t, nil)
	_, out, _ := runEnvRunCLI(t, srv, nil)
	if strings.Contains(out, "DB_PASSWORD") || strings.Contains(out, runSecretValue) || strings.Contains(out, apiclient.MaskedEnvValue) {
		t.Fatalf("secret leaked into child env:\n%s", out)
	}
}

func TestEnvRun_IncludeSecretsRefusedUntilSettingEnabled(t *testing.T) {
	srv := envRunSetup(t, nil)
	code, out, errs := runEnvRunCLI(t, srv, []string{"--include-secrets"})
	if code == 0 || out != "" || !strings.Contains(errs, "env run --enable-secrets") {
		t.Fatalf("want refusal naming the enable command, got %d %q %q", code, out, errs)
	}
}

func TestEnvRun_IncludeSecretsWorksWhenEnabled(t *testing.T) {
	srv := envRunSetup(t, nil)
	var o, e bytes.Buffer
	if c := run("lrtest", []string{"env", "run", "--enable-secrets"}, &o, &e, envMap()); c != exitOK {
		t.Fatalf("enable: %d %s", c, e.String())
	}
	stubPrompts(t, "pw", "123456")
	code, out, errs := runEnvRunCLI(t, srv, []string{"--include-secrets"})
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if !strings.Contains(out, "ENV DB_PASSWORD="+runSecretValue) {
		t.Fatalf("secret missing from child env:\n%s", out)
	}
	if strings.Contains(errs, runSecretValue) {
		t.Fatal("secret printed to stderr")
	}
}

func TestEnvRun_ChildEnvIsScrubbedOfCLICredentials(t *testing.T) {
	srv := envRunSetup(t, nil)
	_, out, _ := runEnvRunCLI(t, srv, nil)
	// The child is this test binary, whose own init sets the no-browser switch.
	out = strings.ReplaceAll(out, "ENV "+envNoBrowser+"=1\n", "")
	for _, bad := range []string{"cli-fake-token", "LEVELRAIL_", "APP_API_URL", "parent-fake-key", "EDITOR"} {
		if strings.Contains(out, bad) {
			t.Errorf("child env contains %q", bad)
		}
	}
	if !strings.Contains(out, "ENV LC_ALL=C") {
		t.Error("LC_* should be kept")
	}
	_, out, _ = runEnvRunCLI(t, srv, []string{"--keep-env"})
	if !strings.Contains(out, "MY_API_KEY=parent-fake-key") || strings.Contains(out, "cli-fake-token") || strings.Contains(out, "APP_API_URL") {
		t.Errorf("keep-env must keep other vars but never the CLI's own:\n%s", out)
	}
}

func TestEnvRun_ValuesNeverOnArgvOrDisk(t *testing.T) {
	srv := envRunSetup(t, nil)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Chdir(tmp)
	code, out, errs := runEnvRunCLI(t, srv, []string{"--verbose"})
	if code != 0 || strings.Contains(out, "ARGV-LEAK") {
		t.Fatalf("exit %d argv leak? %s", code, errs)
	}
	if strings.Contains(errs, runPlainValue) || !strings.Contains(errs, "PLAIN_KEY") {
		t.Fatalf("verbose must show names only:\n%s", errs)
	}
	entries, _ := os.ReadDir(tmp)
	if len(entries) != 0 {
		t.Fatalf("env run wrote files: %v", entries)
	}
}

func TestEnvRun_ExitCodeForwarded(t *testing.T) {
	srv := envRunSetup(t, map[string]string{"ENVRUN_EXIT": "7"})
	if code, _, _ := runEnvRunCLI(t, srv, nil); code != 7 {
		t.Fatalf("exit = %d, want 7", code)
	}
}

func TestEnvRun_RequiresDoubleDashAndCommand(t *testing.T) {
	for _, args := range [][]string{{"env", "run", "web"}, {"env", "run", "web", "--"}, {"env", "run", "web", "echo", "hi"}} {
		var o, e bytes.Buffer
		if c := run("lrtest", args, &o, &e, envMap()); c != exitUsage {
			t.Errorf("%v: exit %d, want %d", args, c, exitUsage)
		}
	}
}

func TestEnvRun_RefusesJSON(t *testing.T) {
	var o, e bytes.Buffer
	if c := run("lrtest", []string{"env", "run", "web", "--json", "--", "true"}, &o, &e, envMap()); c != exitUsage || !strings.Contains(e.String(), "--json") {
		t.Fatalf("exit %d %q", c, e.String())
	}
}

func TestEnvRun_InvalidNamesSkipped(t *testing.T) {
	srv := envRunSetup(t, map[string]string{"1BAD": "x", "BAD-NAME": "x", "HAS_NUL": "a\x00b", "LD_PRELOAD": "/x.so", "GOOD_ONE": "ok"})
	_, out, errs := runEnvRunCLI(t, srv, []string{"--verbose"})
	for _, bad := range []string{"ENV 1BAD", "ENV BAD-NAME", "ENV HAS_NUL", "ENV LD_PRELOAD"} {
		if strings.Contains(out, bad) {
			t.Errorf("child got %q", bad)
		}
	}
	if !strings.Contains(out, "ENV GOOD_ONE=ok") || !strings.Contains(errs, "skipped") {
		t.Errorf("good var or skip count missing:\n%s\n%s", out, errs)
	}
}

func TestEnvRun_ProtectedContextRequiresTypedName(t *testing.T) {
	setupContexts(t)
	protectProd(t)
	args := []string{"env", "run", "web", "--", "true"}
	fakeTerminal(t, true, "yes\n")
	if guard(args, "") == nil {
		t.Fatal("wrong typed name must be refused")
	}
	fakeTerminal(t, true, "prod\n")
	if err := guard(args, ""); err != nil {
		t.Fatalf("typed name must pass: %v", err)
	}
	fakeTerminal(t, false, "")
	if guard(args, "") == nil || guard(args, "prod") == nil {
		t.Fatal("no TTY needs --yes and --context-confirm")
	}
	if err := guard(append([]string{"--yes"}, args...), "prod"); err != nil {
		t.Fatalf("--yes with confirm must pass: %v", err)
	}
}

func TestExecGate_EnvRunEntry(t *testing.T) {
	data, err := os.ReadFile("../../test/execgate/allowlist.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "cmd/levelrail-cli/env_run.go | ") {
		t.Fatal("env_run.go needs an exec gate allowlist entry")
	}
}
