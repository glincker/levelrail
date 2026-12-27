package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsBuildHooks(t *testing.T) {
	var gotMethod, gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A printed hook link asks for the server address after the change itself.
		if r.URL.Path == "/api/v1/settings/dashboard-url" {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		gotMethod, gotPath = r.Method, r.URL.Path
		var b bytes.Buffer
		_, _ = b.ReadFrom(r.Body)
		gotBody = strings.TrimSpace(b.String())
		switch r.Method {
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case http.MethodGet:
			_, _ = w.Write([]byte(`[{"id":"bh_1","name":"cms","trigger_count":2,"last_result":"deployed"}]`))
		default:
			_, _ = w.Write([]byte(`{"id":"bh_1","name":"cms","path":"/api/v1/hooks/deploy/bh_1/tok","token":"tok"}`))
		}
	}))
	t.Cleanup(srv.Close)

	tests := []struct {
		name       string
		args       []string
		wantMethod string
		wantPath   string
		wantBody   string
		wantOut    string
		wantExit   int
	}{
		{"list", []string{"list", "web"}, "GET", "/api/v1/apps/web/build-hooks", "", "deployed", exitOK},
		{"create", []string{"create", "--name", "cms", "--branch", "main", "web"}, "POST", "/api/v1/apps/web/build-hooks", `{"branch":"main","name":"cms"}`, srv.URL + "/api/v1/hooks/deploy/bh_1/tok", exitOK},
		{"create with allowlist", []string{"create", "--name", "cms", "--allow-cidrs", "10.0.0.0/8, 192.0.2.1", "web"}, "POST", "/api/v1/apps/web/build-hooks", `{"allowed_cidrs":["10.0.0.0/8","192.0.2.1"],"branch":"","name":"cms"}`, "shown once", exitOK},
		{"allow", []string{"allow", "--allow-cidrs", "10.0.0.0/8", "web", "bh_1"}, "PATCH", "/api/v1/apps/web/build-hooks/bh_1", `{"allowed_cidrs":["10.0.0.0/8"]}`, "hook cms", exitOK},
		{"allow any", []string{"allow", "--allow-any", "web", "bh_1"}, "PATCH", "/api/v1/apps/web/build-hooks/bh_1", `{"allow_any":true}`, "allows any", exitOK},
		{"allow without list", []string{"allow", "web", "bh_1"}, "", "", "", "", exitUsage},
		{"rotate", []string{"rotate", "web", "bh_1"}, "POST", "/api/v1/apps/web/build-hooks/bh_1/rotate", "", "shown once", exitOK},
		{"revoke", []string{"revoke", "web", "bh_1"}, "DELETE", "/api/v1/apps/web/build-hooks/bh_1", "", "revoked bh_1", exitOK},
		{"create without name", []string{"create", "web"}, "", "", "", "", exitUsage},
		{"revoke without id", []string{"revoke", "web"}, "", "", "", "", exitUsage},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotMethod, gotPath, gotBody = "", "", ""
			var stdout, stderr bytes.Buffer
			args := append([]string{"apps", "build-hooks"}, tc.args...)
			args = append(args, "--token", "t", "--api-url", srv.URL)
			if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != tc.wantExit {
				t.Fatalf("exit = %d, want %d (stderr=%q)", got, tc.wantExit, stderr.String())
			}
			if gotMethod != tc.wantMethod || gotPath != tc.wantPath || gotBody != tc.wantBody {
				t.Errorf("request = %s %s %q, want %s %s %q", gotMethod, gotPath, gotBody, tc.wantMethod, tc.wantPath, tc.wantBody)
			}
			if !strings.Contains(stdout.String(), tc.wantOut) {
				t.Errorf("stdout = %q, want %q", stdout.String(), tc.wantOut)
			}
		})
	}
}

func TestRun_AppsBuildHooksListEmptyShowsNextCommand(t *testing.T) {
	srv, _ := newRecordingServer(t, `[]`)
	stdout, _ := runCLIExpectOK(t, []string{"apps", "build-hooks", "list", "web", "--api-url", srv.URL})
	if !strings.Contains(stdout, "apps build-hooks create web --name NAME") {
		t.Errorf("stdout = %q", stdout)
	}
	stdout, _ = runCLIExpectOK(t, []string{"apps", "build-hooks", "list", "web", "--json", "--api-url", srv.URL})
	if strings.TrimSpace(stdout) != "[]" {
		t.Errorf("json = %q", stdout)
	}
}
