package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun_ParityWave2Verbs(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		wantMethod string
		wantPath   string
		wantQuery  string
		wantBody   string
	}{
		{"database key", []string{"databases", "key", "main"}, http.MethodGet, "/api/v1/databases/main/key", "", ""},
		{"database discard", []string{"databases", "provision-discard", "main", "--yes"}, http.MethodPost, "/api/v1/databases/main/provision/discard", "", ""},
		{"database rows", []string{"databases", "table-rows", "main", "public", "users", "--param", "limit=5"}, http.MethodGet, "/api/v1/databases/main/tables/public/users/rows", "limit=5", ""},
		{"database grant delete", []string{"databases", "grant-delete", "main", "pol", "user", "u1", "--yes"}, http.MethodDelete, "/api/v1/databases/main/access/grants/pol/user/u1", "", ""},
		{"app lb import", []string{"apps", "loadbalancer-import", "web", "--set", "dry_run=true"}, http.MethodPost, "/api/v1/apps/web/loadbalancer/import", "", `"dry_run":true`},
		{"app status link revoke", []string{"apps", "status-link-revoke", "web", "r1", "--yes"}, http.MethodDelete, "/api/v1/apps/web/pipeline-runs/r1/status-link", "", ""},
		{"domain validate", []string{"domains", "standalone-validate", "--set", "domain=a.example.com"}, http.MethodPost, "/api/v1/domains/standalone/validate", "", `"domain":"a.example.com"`},
		{"agent sign-in approve", []string{"agents", "sign-in-approve", "ABCD-1234", "--yes"}, http.MethodPost, "/api/v1/agents/sign-in/requests/ABCD-1234/approve", "", ""},
		{"protect confirm", []string{"cloudflare", "protect-confirm", "--set", "rollout_id=r9", "--yes"}, http.MethodPost, "/api/v1/cloudflare/protect/confirm", "", `"rollout_id":"r9"`},
		{"doctor run", []string{"doctor", "system-check-run", "disk"}, http.MethodPost, "/api/v1/system/doctor/checks/disk/run", "", ""},
		{"deploy attempts", []string{"apps", "deploy-attempts", "--param", "limit=5"}, http.MethodGet, "/api/v1/apps-deploy-attempts", "limit=5", ""},
		{"dockerhub tags", []string{"registry", "dockerhub-tags", "library", "nginx"}, http.MethodGet, "/api/v1/dockerhub/repositories/library/nginx/tags", "", ""},
		{"device approve", []string{"auth", "device-approve", "AB-12", "--yes"}, http.MethodPost, "/api/v1/auth/device/AB-12/approve", "", ""},
		{"upgrade smoke", []string{"upgrade", "smoke-status"}, http.MethodGet, "/api/v1/updates/self-upgrade/smoke", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotMethod, gotPath, gotQuery, gotBody string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				gotMethod, gotPath, gotQuery, gotBody = r.Method, r.URL.Path, r.URL.RawQuery, string(b)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			}))
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			args := append(append([]string{}, tc.args...), "--api-url", srv.URL, "--token", "tok")
			if code := run("levelrail-cli", args, &stdout, &stderr, func(string) (string, bool) { return "", false }); code != exitOK {
				t.Fatalf("exit %d: %s", code, stderr.String())
			}
			if gotMethod != tc.wantMethod || gotPath != tc.wantPath || gotQuery != tc.wantQuery {
				t.Fatalf("got %s %s?%s, want %s %s?%s", gotMethod, gotPath, gotQuery, tc.wantMethod, tc.wantPath, tc.wantQuery)
			}
			if !strings.Contains(gotBody, tc.wantBody) {
				t.Fatalf("body %q lacks %q", gotBody, tc.wantBody)
			}
		})
	}
}

func TestRun_ParityWave2DestructiveNeedsConfirmation(t *testing.T) {
	var hit bool
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	args := []string{"agents", "sign-in-deny", "CODE", "--api-url", srv.URL, "--token", "tok"}
	if code := run("levelrail-cli", args, &stdout, &stderr, func(string) (string, bool) { return "", false }); code == exitOK {
		t.Fatal("deny ran without --yes")
	}
	if hit {
		t.Fatal("the API was called without confirmation")
	}
}

func TestRun_ParityWave2FaviconWritesFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/cloudflare/zones/z1/favicon" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNGdata"))
	}))
	defer srv.Close()
	dest := filepath.Join(t.TempDir(), "f.png")
	var stdout, stderr bytes.Buffer
	args := []string{"cloudflare", "zone-favicon", "z1", "--out", dest, "--api-url", srv.URL, "--token", "tok"}
	if code := run("levelrail-cli", args, &stdout, &stderr, func(string) (string, bool) { return "", false }); code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	b, err := os.ReadFile(dest) //nolint:gosec // a temp file the test just wrote
	if err != nil || !strings.HasPrefix(string(b), "\x89PNG") {
		t.Fatalf("file = %q, %v", b, err)
	}
}

func TestRun_ParityWave2HelpDoesNotCallAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("help called the API") }))
	defer srv.Close()
	for group, verbs := range parityExtraVerbs() {
		for name := range verbs {
			var stdout, stderr bytes.Buffer
			run("levelrail-cli", []string{group, name, "--help", "--api-url", srv.URL, "--token", "tok"}, &stdout, &stderr, func(string) (string, bool) { return "", false })
		}
	}
}
