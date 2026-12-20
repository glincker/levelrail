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

func sseServer(t *testing.T, wantPath string, events ...string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != wantPath {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, ev := range events {
			_, _ = io.WriteString(w, "data: "+ev+"\n\n")
			w.(http.Flusher).Flush()
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func runCLI(args ...string) (code int, stdout, stderr string) {
	var o, e bytes.Buffer
	code = run("levelrail-cli", args, &o, &e, func(string) (string, bool) { return "", false })
	return code, o.String(), e.String()
}

func TestDomainsDiagnoseFollow(t *testing.T) {
	srv := sseServer(t, "/api/v1/domains/app.example.com/diagnose/stream",
		`{"type":"check","check":{"id":"dns","title":"DNS points here","state":"pass"}}`,
		`{"type":"done","report":{"domain":"app.example.com","status":"healthy","checks":[]}}`)
	code, out, errOut := runCLI("domains", "diagnose", "app.example.com", "--follow", "--api-url", srv.URL, "--token", "t")
	if code != exitOK || !strings.Contains(out, "[pass] DNS points here") || !strings.Contains(out, "app.example.com") {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
	code, out, _ = runCLI("domains", "diagnose", "app.example.com", "--follow", "--json", "--api-url", srv.URL, "--token", "t")
	if lines := strings.Split(strings.TrimSpace(out), "\n"); code != exitOK || len(lines) != 2 {
		t.Fatalf("json code %d lines %q", code, out)
	}
	if code, _, _ = runCLI("domains", "diagnose", "app.example.com", "--follow", "--fix", "--api-url", srv.URL, "--token", "t"); code == exitOK {
		t.Fatal("--follow with --fix must fail")
	}
}

func TestGoLiveFollowExitCodes(t *testing.T) {
	snap := `{"type":"checklist","checklist":{"app":"web","domain":"a.example.com","state":"waiting","steps":[]}}`
	live := sseServer(t, "/api/v1/apps/web/go-live/stream", snap, `{"type":"done","reason":"live"}`)
	if code, out, errOut := runCLI("go-live", "web", "a.example.com", "--follow", "--api-url", live.URL, "--token", "t"); code != exitOK || !strings.Contains(out, "go live: web on a.example.com") {
		t.Fatalf("live: code %d out %q err %q", code, out, errOut)
	}
	budget := sseServer(t, "/api/v1/apps/web/go-live/stream", snap, `{"type":"done","reason":"budget"}`)
	if code, out, _ := runCLI("go-live", "web", "a.example.com", "--follow", "--api-url", budget.URL, "--token", "t"); code != exitNotLive || !strings.Contains(out, "stopped: budget") {
		t.Fatalf("budget: code %d out %q", code, out)
	}
}

func TestDatabasesProvisionStream(t *testing.T) {
	ready := sseServer(t, "/api/v1/databases/db1/provision/stream",
		`{"attempt_id":"a1","status":"running","steps":[{"step":"pull_image","status":"started"}]}`,
		`{"attempt_id":"a1","status":"ready","steps":[{"step":"pull_image","status":"done"}]}`)
	if code, out, errOut := runCLI("databases", "provision-stream", "db1", "--api-url", ready.URL, "--token", "t"); code != exitOK || !strings.Contains(out, "provisioning a1 (ready)") {
		t.Fatalf("ready: code %d out %q err %q", code, out, errOut)
	}
	failed := sseServer(t, "/api/v1/databases/db1/provision/stream", `{"attempt_id":"a2","status":"failed","steps":[],"failure":{"step":"start","reason":"port busy"}}`)
	if code, out, _ := runCLI("databases", "provision-stream", "db1", "--json", "--api-url", failed.URL, "--token", "t"); code != exitAPIError || !strings.Contains(out, `"status":"failed"`) {
		t.Fatalf("failed: code %d out %q", code, out)
	}
	if code, _, _ := runCLI("databases", "provision-stream", "--api-url", ready.URL, "--token", "t"); code != exitUsage {
		t.Fatalf("missing name: code %d", code)
	}
}

func TestContainerFilesDownload(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("path") == "/missing" {
			http.Error(w, `{"error":"no such file"}`, http.StatusNotFound)
			return
		}
		gotPath = r.URL.Query().Get("path")
		_, _ = io.WriteString(w, "file body")
	}))
	defer srv.Close()
	dest := filepath.Join(t.TempDir(), "out.txt")
	base := []string{"--api-url", srv.URL, "--token", "t"}
	args := func(more ...string) []string {
		return append(append([]string{"apps", "container-files-download", "web", "/app/log.txt"}, more...), base...)
	}
	if code, _, _ := runCLI(args()...); code == exitOK {
		t.Fatal("missing --out must fail")
	}
	if code, out, errOut := runCLI(args("--out", dest)...); code != exitOK || !strings.Contains(out, "saved 9 bytes") {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
	if b, _ := os.ReadFile(dest); string(b) != "file body" || gotPath != "/app/log.txt" { //nolint:gosec // test temp path
		t.Fatalf("file %q path %q", b, gotPath)
	}
	if code, _, _ := runCLI(args("--out", dest)...); code == exitOK {
		t.Fatal("existing file must be refused without --force")
	}
	if code, _, _ := runCLI(args("--out", dest, "--force")...); code != exitOK {
		t.Fatal("--force must replace the file")
	}
	missing := filepath.Join(t.TempDir(), "gone.txt")
	if code, _, _ := runCLI(append([]string{"apps", "container-files-download", "web", "/missing", "--out", missing}, base...)...); code == exitOK {
		t.Fatal("a 404 must fail")
	}
	entries, _ := os.ReadDir(filepath.Dir(missing))
	if len(entries) != 0 {
		t.Fatalf("failed download left %d files behind", len(entries))
	}
}

func TestProjectTemplateAndStepUpStatus(t *testing.T) {
	var method, path, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		method, path, body = r.Method, r.URL.Path, string(b)
		_, _ = io.WriteString(w, `{"id":"t1","name":"stack","required_env_keys":["DB_URL"],"requires_configuration":true,"methods":["password"]}`)
	}))
	defer srv.Close()
	base := []string{"--api-url", srv.URL, "--token", "t"}
	code, out, errOut := runCLI(append([]string{"projects", "save-as-template", "p1", "--template-name", "stack", "--description", "d"}, base...)...)
	if code != exitOK || method != http.MethodPost || path != "/api/v1/projects/p1/save-as-template" || !strings.Contains(body, `"name":"stack"`) {
		t.Fatalf("code %d %s %s body %q err %q", code, method, path, body, errOut)
	}
	if !strings.Contains(out, "DB_URL") || strings.Contains(out, "secret") {
		t.Fatalf("out %q", out)
	}
	if code, _, _ = runCLI(append([]string{"auth", "step-up-status"}, base...)...); code != exitOK || method != http.MethodGet || path != "/api/v1/auth/step-up" {
		t.Fatalf("step-up: code %d %s %s", code, method, path)
	}
}
