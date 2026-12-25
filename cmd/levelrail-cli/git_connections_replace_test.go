package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func replaceTokenServer(t *testing.T, seen *[]string, body *string) *httptest.Server {
	t.Helper()
	conn := apiclient.GitProviderConnectionResource{ID: "gc_1", Provider: "gitlab", Label: "Work", AccountName: "ann", Host: "git.example.com", AuthMethod: "token", SourceCount: 2}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = append(*seen, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode([]apiclient.GitProviderConnectionResource{conn, {ID: "gc_2", Label: "Browser", AuthMethod: "oauth"}})
		case r.URL.Path == "/api/v1/git-connections":
			raw, _ := io.ReadAll(r.Body)
			*body = string(raw)
			_ = json.NewEncoder(w).Encode(apiclient.ReplaceGitTokenResult{GitProviderConnectionResource: conn, Sources: []string{"web", "worker"}})
		case strings.HasSuffix(r.URL.Path, "/web/git-source/validate"):
			_ = json.NewEncoder(w).Encode(apiclient.GitAccessResult{OK: true})
		case strings.HasSuffix(r.URL.Path, "/validate"):
			_ = json.NewEncoder(w).Encode(apiclient.GitAccessResult{Fix: &apiclient.GitAccessFix{Hint: "grant access to the repository"}})
		default:
			_ = json.NewEncoder(w).Encode(apiclient.GitSourceDeployResult{App: "web", Started: true})
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRun_GitProvidersReplaceToken_ChecksAppsAndHidesToken(t *testing.T) {
	var seen []string
	var body string
	srv := replaceTokenServer(t, &seen, &body)
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("glpat-new\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb strings.Builder
	code := run("levelrail-cli-test", []string{"git-providers", "replace-token", "gc_1", "--token-file", file, "--yes", "--redeploy", "web", "--redeploy", "worker", "--api-url", srv.URL}, &out, &errb, envMap())
	if code != exitCheckFailed {
		t.Fatalf("exit = %d, want %d because worker has no access (stderr %q)", code, exitCheckFailed, errb.String())
	}
	if body != `{"replace_connection_id":"gc_1","token":"glpat-new"}` {
		t.Fatalf("body = %s", body)
	}
	for _, want := range []string{"web: access ok, deploy started", "worker: grant access to the repository"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("stdout missing %q:\n%s", want, out.String())
		}
	}
	if !strings.Contains(errb.String(), "ann on git.example.com") {
		t.Errorf("the plan must name the account: %q", errb.String())
	}
	if strings.Contains(out.String()+errb.String(), "glpat-new") {
		t.Fatal("the token was printed")
	}
	if slices.Contains(seen, "POST /api/v1/apps/worker/git-source/deploy") {
		t.Fatal("an app without access must not be deployed")
	}
}

func TestRun_GitProvidersReplaceToken_Refusals(t *testing.T) {
	dir := t.TempDir()
	one, two := filepath.Join(dir, "one"), filepath.Join(dir, "two")
	for path, v := range map[string]string{one: "glpat-new", two: "glpat-new\nother-line"} {
		if err := os.WriteFile(path, []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, tt := range map[string]struct {
		args []string
		want string
	}{
		"browser connection": {[]string{"gc_2", "--token-file", one, "--yes"}, "authorized in the browser"},
		"unknown id":         {[]string{"gc_9", "--token-file", one, "--yes"}, "no git connection has the id"},
		"two values":         {[]string{"gc_1", "--token-file", two, "--yes"}, "only the token"},
		"no confirmation":    {[]string{"gc_1", "--token-file", one, "--no-input"}, "--yes"},
		"no token file":      {[]string{"gc_1"}, "requires <id> and --token-file"},
	} {
		t.Run(name, func(t *testing.T) {
			var seen []string
			var body string
			srv := replaceTokenServer(t, &seen, &body)
			var out, errb strings.Builder
			code := run("levelrail-cli-test", append([]string{"git-providers", "replace-token", "--api-url", srv.URL}, tt.args...), &out, &errb, envMap())
			if code == exitOK || !strings.Contains(errb.String(), tt.want) || strings.Contains(errb.String(), "glpat-new") {
				t.Fatalf("exit = %d stderr = %q", code, errb.String())
			}
			if body != "" {
				t.Fatal("nothing may be sent on a refusal")
			}
		})
	}
}
