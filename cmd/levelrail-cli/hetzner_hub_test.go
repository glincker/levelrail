package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun_HubHetzner_ConnectInventoryStatus(t *testing.T) {
	var gotBody, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "PUT /api/v1/hetzner":
			b, _ := io.ReadAll(r.Body)
			gotBody = string(b)
			_, _ = w.Write([]byte(`{"connected":true,"check":{"status":"active","valid":true,"readable_kinds":["servers"],"missing_kinds":[]},"help":{}}`))
		case "GET /api/v1/hetzner/inventory":
			gotQuery = r.URL.RawQuery
			_, _ = w.Write([]byte(`{"kind":"firewalls","items":[],"total":0,"limit":50,"offset":0}`))
		case "GET /api/v1/hetzner":
			_, _ = w.Write([]byte(`{"connected":false,"help":{"token_url":"https://example.test/"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	file := filepath.Join(t.TempDir(), "tok")
	if err := os.WriteFile(file, []byte("abc123token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ := runCLIExpectOK(t, []string{"hub", "hetzner", "connect", "--token-file", file, "--api-url", srv.URL})
	if gotBody != `{"allow_narrower":false,"token":"abc123token"}` || !strings.Contains(out, "token check: active") {
		t.Fatalf("connect body %q out %q", gotBody, out)
	}

	out, _ = runCLIExpectOK(t, []string{"hub", "hetzner", "inventory", "--kind", "firewalls", "--json", "--api-url", srv.URL})
	var page struct {
		Items []any `json:"items"`
	}
	if json.Unmarshal([]byte(out), &page) != nil || page.Items == nil || gotQuery != "kind=firewalls" {
		t.Fatalf("inventory %q query %q", out, gotQuery)
	}

	out, _ = runCLIExpectOK(t, []string{"hub", "hetzner", "status", "--api-url", srv.URL})
	if !strings.Contains(out, "not connected") {
		t.Fatalf("status %q", out)
	}
}

func TestRun_HubHetzner_ServerWrites(t *testing.T) {
	var calls []string
	var delBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/hetzner/servers/7/actions/reboot":
			_, _ = w.Write([]byte(`{"dry_run":false,"resource":{"kind":"servers","id":"7","name":"web-1"},"action":{"id":"42","command":"reboot_server","status":"running"},"actions":[{"id":"42","command":"reboot_server","status":"running"}]}`))
		case "DELETE /api/v1/hetzner/servers/7":
			b, _ := io.ReadAll(r.Body)
			delBody = string(b)
			_, _ = w.Write([]byte(`{"dry_run":true,"resource":{"kind":"servers","id":"7","name":"web-1"},"change":{"delete":true},"critical":true,"step_up":{"required":true,"reason":"permanently deletes a server"}}`))
		case "GET /api/v1/hetzner/actions/42":
			_, _ = w.Write([]byte(`{"id":"42","command":"reboot_server","status":"success","progress":100}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	out, _ := runCLIExpectOK(t, []string{"hub", "hetzner", "server", "reboot", "7", "--api-url", srv.URL})
	if !strings.Contains(out, "started action 42") {
		t.Fatalf("reboot out %q", out)
	}
	out, _ = runCLIExpectOK(t, []string{"hub", "hetzner", "server", "delete", "7", "--confirm", "web-1", "--dry-run", "--json", "--api-url", srv.URL})
	if !strings.Contains(delBody, `"dry_run":true`) || !strings.Contains(delBody, `"confirm":"web-1"`) || !strings.Contains(out, `"required": true`) {
		t.Fatalf("delete body %q out %q", delBody, out)
	}
	out, _ = runCLIExpectOK(t, []string{"hub", "hetzner", "action", "get", "42", "--api-url", srv.URL})
	if !strings.Contains(out, "success") {
		t.Fatalf("action out %q", out)
	}
	var stdout, stderr bytes.Buffer
	code := run("levelrail-cli", []string{"hub", "hetzner", "server", "delete", "7", "--api-url", srv.URL}, &stdout, &stderr, func(string) (string, bool) { return "", false })
	if code == exitOK || !strings.Contains(stdout.String()+stderr.String(), "--confirm") {
		t.Fatalf("delete without confirm: code %d %q %q", code, stdout.String(), stderr.String())
	}
}
