package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun_HubDigitalOcean_ConnectInventoryWrites(t *testing.T) {
	bodies := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		key := r.Method + " " + r.URL.Path
		b, _ := io.ReadAll(r.Body)
		bodies[key] = string(b)
		switch key {
		case "PUT /api/v1/digitalocean":
			_, _ = w.Write([]byte(`{"connected":true,"check":{"status":"active","valid":true,"readable_kinds":["droplets"],"missing_kinds":[]},"help":{}}`))
		case "GET /api/v1/digitalocean/inventory":
			bodies["query"] = r.URL.RawQuery
			_, _ = w.Write([]byte(`{"kind":"domain_records","domain":"example.test","items":[{"id":"9","name":"www","status":"","region":"","tags":["web"]}],"total":1,"limit":50,"offset":0}`))
		case "PUT /api/v1/digitalocean/droplets/5/tags":
			_, _ = w.Write([]byte(`{"dry_run":true,"resource":{"kind":"droplets","id":"5","name":"web-1"},"change":{"tags":["a"],"add":["a"],"remove":["b"]},"critical":true,"step_up":{"required":true,"reason":"removes a tag a firewall uses to protect this droplet"}}`))
		case "POST /api/v1/digitalocean/domains/example.test/records":
			_, _ = w.Write([]byte(`{"dry_run":false,"resource":{"kind":"domain_records","id":"77","name":"www","domain":"example.test"},"actions":[],"record":{"id":"77","type":"A","name":"www","data":"203.0.113.9"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	file := filepath.Join(t.TempDir(), "tok")
	if err := os.WriteFile(file, []byte("dop_v1_abc123token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ := runCLIExpectOK(t, []string{"hub", "digitalocean", "connect", "--token-file", file, "--api-url", srv.URL})
	if bodies["PUT /api/v1/digitalocean"] != `{"token":"dop_v1_abc123token"}` || !strings.Contains(out, "token check: active") || strings.Contains(out, "abc123") {
		t.Fatalf("connect body %q out %q", bodies["PUT /api/v1/digitalocean"], out)
	}

	out, _ = runCLIExpectOK(t, []string{"hub", "digitalocean", "inventory", "--kind", "domain_records", "--domain", "example.test", "--api-url", srv.URL})
	if bodies["query"] != "domain=example.test&kind=domain_records" || !strings.Contains(out, "www") || !strings.Contains(out, "1 of 1") {
		t.Fatalf("inventory query %q out %q", bodies["query"], out)
	}

	out, _ = runCLIExpectOK(t, []string{"hub", "digitalocean", "droplet", "tags", "5", "--tag", "a", "--dry-run", "--api-url", srv.URL})
	if got := bodies["PUT /api/v1/digitalocean/droplets/5/tags"]; got != `{"dry_run":true,"tags":["a"]}` || !strings.Contains(out, "dry run") || !strings.Contains(out, "--otp") {
		t.Fatalf("tags body %q out %q", got, out)
	}

	out, _ = runCLIExpectOK(t, []string{"hub", "digitalocean", "record", "create", "example.test", "--type", "A", "--name", "www", "--data", "203.0.113.9", "--api-url", srv.URL})
	got := bodies["POST /api/v1/digitalocean/domains/example.test/records"]
	if !strings.Contains(got, `"dry_run":false`) || !strings.Contains(got, `"data":"203.0.113.9"`) || !strings.Contains(out, "record 77 A www") {
		t.Fatalf("record body %q out %q", got, out)
	}
}
