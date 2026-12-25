package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_SettingsDashboardURL_Get(t *testing.T) {
	var gotPath string
	srv := newListEchoServer(t, &gotPath, dashboardURLResource{DashboardURL: "https://dash.example.com"})
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"settings", "dashboard-url", "get", "--api-url", srv.URL})
	if gotPath != "/api/v1/settings/dashboard-url" {
		t.Errorf("path = %s", gotPath)
	}
	if !strings.Contains(stdout, "dashboard_url: https://dash.example.com") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestRun_SettingsDashboardURL_Set(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody dashboardURLResource
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(gotBody)
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"settings", "dashboard-url", "set", "--url", "https://dash.example.com", "--api-url", srv.URL})
	if gotMethod != http.MethodPut || gotPath != "/api/v1/settings/dashboard-url" {
		t.Errorf("method/path = %s %s", gotMethod, gotPath)
	}
	if gotBody.DashboardURL != "https://dash.example.com" {
		t.Errorf("body = %+v", gotBody)
	}
	if !strings.Contains(stdout, "dashboard_url: https://dash.example.com") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestRun_SettingsDashboardURL_SetAcceptsPasskeyReset(t *testing.T) {
	// A pinned profile in the real home directory would refuse this test server.
	setTestHome(t, t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/settings/dashboard-url" {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		if body["accept_passkey_reset"] != true {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"passkeys on old.test stop working","code":"passkeys_would_stop"}`))
			return
		}
		_, _ = w.Write([]byte(`{"dashboard_url":"https://new.test"}`))
	}))
	defer srv.Close()

	args := []string{"settings", "dashboard-url", "set", "--url", "https://new.test", "--api-url", srv.URL}
	var stdout, stderr strings.Builder
	if code := run("levelrail-cli", args, &stdout, &stderr, func(string) (string, bool) { return "", false }); code == 0 {
		t.Fatal("set succeeded without the confirmation")
	}
	if !strings.Contains(stderr.String(), "old.test") || !strings.Contains(stderr.String(), "--accept-passkey-reset") {
		t.Errorf("stderr = %q", stderr.String())
	}
	runCLIExpectOK(t, append(args, "--accept-passkey-reset"))
}

func TestRun_SettingsDashboardURL_SetAcceptsUnverified(t *testing.T) {
	setTestHome(t, t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		if body["accept_unverified"] != true {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"cannot check nas.local","code":"dashboard_url_unverified"}`))
			return
		}
		_, _ = w.Write([]byte(`{"dashboard_url":"https://nas.local"}`))
	}))
	defer srv.Close()

	args := []string{"settings", "dashboard-url", "set", "--url", "https://nas.local", "--api-url", srv.URL}
	var stdout, stderr strings.Builder
	if code := run("levelrail-cli", args, &stdout, &stderr, func(string) (string, bool) { return "", false }); code == 0 {
		t.Fatal("set succeeded without the confirmation")
	}
	if !strings.Contains(stderr.String(), "--accept-unverified") {
		t.Errorf("stderr = %q", stderr.String())
	}
	runCLIExpectOK(t, append(args, "--accept-unverified"))
}
