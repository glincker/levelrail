package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppsUpdateIconSendsIconAndClears(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			got = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&got)
		}
		_, _ = w.Write([]byte(`{"name":"web","image":"nginx","icon":"redis"}`))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "update", "web", "--icon", "redis", "--api-url", srv.URL})
	if got["icon"] != "redis" {
		t.Fatalf("PUT icon = %v, want redis", got["icon"])
	}
	if !strings.Contains(stdout, "icon set to redis") {
		t.Fatalf("stdout = %q", stdout)
	}

	runCLIExpectOK(t, []string{"apps", "update", "web", "--icon", "", "--api-url", srv.URL})
	if v, ok := got["icon"]; !ok || v != "" {
		t.Fatalf("clear must send icon as empty string, got %v present=%v", v, ok)
	}
}

func TestAppsRegistryCredentialFlag(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut || r.Method == http.MethodPost {
			got = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&got)
		}
		_, _ = w.Write([]byte(`{"name":"web","image":"ghcr.io/acme/web:1"}`))
	}))
	defer srv.Close()

	for _, name := range []string{"ghcr", ""} {
		runCLIExpectOK(t, []string{"apps", "update", "web", "--registry-credential", name, "--api-url", srv.URL})
		if v, ok := got["registry_credential"]; !ok || v != name || len(got) != 1 {
			t.Fatalf("update with %q sent %v, want only that field", name, got)
		}
	}

	runCLIExpectOK(t, []string{"apps", "create", "--name", "web", "--image", "ghcr.io/acme/web:1", "--port", "80", "--registry-credential", "ghcr", "--api-url", srv.URL})
	if got["registry_credential"] != "ghcr" {
		t.Fatalf("create sent %v", got)
	}

	got = nil
	var out, errb strings.Builder
	code := run("levelrail-cli-test", []string{"apps", "create", "--name", "web", "--repo", "https://github.com/acme/web", "--port", "80", "--registry-credential", "ghcr", "--api-url", srv.URL, "--token", "t"}, &out, &errb, envMap())
	if code == exitOK || got != nil {
		t.Fatalf("a git build must refuse the flag before creating anything: exit %d, sent %v", code, got)
	}
}

func TestAppsUpdateUserAndWorkingDir(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"name":"web","image":"nginx"}`))
	}))
	defer srv.Close()

	runCLIExpectOK(t, []string{"apps", "update", "web", "--user", "1000:1000", "--working-dir", "/app", "--api-url", srv.URL})
	if got["user"] != "1000:1000" || got["working_dir"] != "/app" || len(got) != 2 {
		t.Fatalf("PUT sent %v", got)
	}
	runCLIExpectOK(t, []string{"apps", "update", "web", "--user", "", "--api-url", srv.URL})
	if v, ok := got["user"]; !ok || v != "" || len(got) != 1 {
		t.Fatalf("clear sent %v", got)
	}
}
