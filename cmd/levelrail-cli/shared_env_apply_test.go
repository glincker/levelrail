package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// sharedApplyServer has one existing plain key. "other" overrides it, so usage leaves it out.
type sharedApplyServer struct {
	usageReads  int
	changeAfter int
	calls       []string
	restarted   map[string]bool
}

func (s *sharedApplyServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1")
	if r.Method != http.MethodGet {
		s.calls = append(s.calls, r.Method+" "+path)
	}
	write := func(body string) { _, _ = io.WriteString(w, body) } //nolint:gosec // G705: fixed JSON from this test server, no request data
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case path == "/projects/p1/env/all":
		write(`[{"key":"LOG","value":"debug"},{"key":"TOKEN","secret":true}]`)
	case path == "/projects/p1/env/usage":
		s.usageReads++
		apps := `"a-ok","b-stopped","c-locked","d-prod","d-unlisted","e-bad","f-later"`
		if s.changeAfter > 0 && s.usageReads > s.changeAfter {
			apps += `,"g-new"`
		}
		write(`[{"key":"LOG","apps":[` + apps + `],"hidden_apps":2}]`)
	case path == "/projects/p1/env" && r.Method == http.MethodGet:
		write(`{"LOG":"debug"}`)
	case path == "/projects/p1/env":
		write(`{}`)
	case path == "/environments":
		write(`[{"id":"env_prod","name":"prod","protected":true}]`)
	case len(parts) == 2 && parts[0] == "apps":
		env := map[string]string{"d-prod": "env_prod", "d-unlisted": "env_hidden"}[parts[1]]
		write(`{"name":"` + parts[1] + `","environment_id":"` + env + `","suspended":` + map[bool]string{true: "true", false: "false"}[parts[1] == "b-stopped"] + `}`)
	case len(parts) == 3 && parts[2] == "protection":
		write(`{"protected":` + map[bool]string{true: "true", false: "false"}[parts[1] == "c-locked"] + `}`)
	case len(parts) == 3 && parts[2] == "deploy-attempts":
		if s.restarted[parts[1]] {
			write(`[{"id":"d_new","source":"restart"}]`)
			return
		}
		write(`[]`)
	case len(parts) == 3 && parts[2] == "restart":
		s.restarted[parts[1]] = true
		write(`{"name":"` + parts[1] + `"}`)
	case len(parts) == 4 && parts[2] == "deploys":
		outcome := "healthy"
		if parts[1] == "e-bad" {
			outcome = "failed"
		}
		write(`{"id":"d_new","outcome":"` + outcome + `"}`)
	default:
		w.WriteHeader(http.StatusNotFound)
		write(`{"error":"not found"}`)
	}
}

func runSharedApplyCLI(t *testing.T, s *sharedApplyServer, args ...string) (int, string) {
	t.Helper()
	s.restarted = map[string]bool{}
	srv := httptest.NewServer(s)
	defer srv.Close()
	var out, errOut bytes.Buffer
	argv := append([]string{"shared-env"}, args...)
	argv = append(argv, "--scope", "project", "--id", "p1", "--api-url", srv.URL)
	code := run("lr", argv, &out, &errOut, envMap())
	return code, out.String() + errOut.String()
}

func TestRun_SharedEnvSet_WithoutApplyListsAppsAndRestartsNothing(t *testing.T) {
	s := &sharedApplyServer{}
	code, got := runSharedApplyCLI(t, s, "set", "LOG", "info")
	if code != exitOK || !strings.Contains(got, "lr apps restart a-ok --wait") || !strings.Contains(got, "2 more app(s)") {
		t.Fatalf("code %d output %s", code, got)
	}
	if !slices.Equal(s.calls, []string{"PUT /projects/p1/env"}) {
		t.Fatalf("calls %v", s.calls)
	}
}

func TestRun_SharedEnvSet_ApplyStopsAtFirstUnhealthyApp(t *testing.T) {
	s := &sharedApplyServer{}
	code, got := runSharedApplyCLI(t, s, "set", "LOG", "info", "--apply", "--yes")
	if code != exitDeployNotHealthy {
		t.Fatalf("code %d output %s", code, got)
	}
	want := []string{"PUT /projects/p1/env", "POST /apps/a-ok/restart", "POST /apps/e-bad/restart"}
	if !slices.Equal(s.calls, want) {
		t.Fatalf("calls %v, want %v", s.calls, want)
	}
	for _, line := range []string{`old value: "debug"`, "a-ok: restarted", "b-stopped: skipped stopped", "c-locked: skipped protected",
		"d-prod: skipped protected", "d-unlisted: skipped protected", "e-bad: failed", "f-later: not restarted", "2 more app(s) not restarted"} {
		if !strings.Contains(got, line) {
			t.Errorf("missing %q in %s", line, got)
		}
	}
}

func TestRun_SharedEnvApplyRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		server *sharedApplyServer
		args   []string
		want   string
	}{
		"no confirmation":                      {&sharedApplyServer{}, []string{"set", "LOG", "info", "--apply"}, "pass --yes"},
		"plan changed":                         {&sharedApplyServer{changeAfter: 1}, []string{"set", "LOG", "info", "--apply", "--yes"}, "changed after the plan"},
		"secret key without --secret":          {&sharedApplyServer{}, []string{"set", "TOKEN", "x", "--apply", "--yes"}, "is a secret var"},
		"secret key without --secret or apply": {&sharedApplyServer{}, []string{"set", "TOKEN", "x"}, "is a secret var"},
		"delete in use":                        {&sharedApplyServer{}, []string{"delete", "LOG", "--apply", "--yes"}, "pass --force"},
		"delete wrong way":                     {&sharedApplyServer{}, []string{"delete", "LOG", "--secret", "--force", "--apply", "--yes"}, "without --secret"},
	} {
		t.Run(name, func(t *testing.T) {
			code, got := runSharedApplyCLI(t, tc.server, tc.args...)
			if code == exitOK || !strings.Contains(got, tc.want) {
				t.Fatalf("code %d output %s", code, got)
			}
			if len(tc.server.calls) != 0 {
				t.Fatalf("nothing may change, got %v", tc.server.calls)
			}
		})
	}
}

func TestRun_SharedEnvSet_PlanRedactsSensitiveNewValue(t *testing.T) {
	const value = "plain-but-sensitive-1234"
	_, got := runSharedApplyCLI(t, &sharedApplyServer{}, "set", "API_TOKEN", value, "--apply")
	if !strings.Contains(got, "new value:") || strings.Contains(got, value) {
		t.Fatalf("output %s", got)
	}
}
