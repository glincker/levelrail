package main

import (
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
	if gotBody != `{"token":"abc123token"}` || !strings.Contains(out, "token check: active") {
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
