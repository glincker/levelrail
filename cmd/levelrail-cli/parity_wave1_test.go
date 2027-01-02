package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_ParityWave1Verbs(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		wantMethod string
		wantPath   string
		wantBody   string
	}{
		{"summary node-profile", []string{"summary", "node-profile", "n1"}, http.MethodGet, "/api/v1/nodes/n1/profile", ""},
		{"summary connect-info", []string{"summary", "connect-info"}, http.MethodGet, "/api/v1/client/connect-info", ""},
		{"limits bootstrap-show", []string{"limits", "bootstrap-show"}, http.MethodGet, "/api/v1/bootstrap-scripts/limits", ""},
		{"summary slo", []string{"summary", "slo"}, http.MethodGet, "/api/v1/slo/summary", ""},
		{"summary overview", []string{"summary", "overview"}, http.MethodGet, "/api/v1/overview", ""},
		{"summary client-capabilities", []string{"summary", "client-capabilities"}, http.MethodGet, "/api/v1/client-capabilities", ""},
		{"summary csp-reports", []string{"summary", "csp-reports"}, http.MethodGet, "/api/v1/system/csp-reports", ""},
		{"summary cloudflare", []string{"summary", "cloudflare"}, http.MethodGet, "/api/v1/cloudflare/inventory/summary", ""},
		{"catalog fields", []string{"catalog", "fields", "app"}, http.MethodGet, "/api/v1/field-descriptors/app", ""},
		{"limits set", []string{"limits", "team-set", "t1", "--set", "max_apps=5", "--set", "strict=true"}, http.MethodPut, "/api/v1/teams/t1/quota", `"max_apps":5`},
		{"limits clear", []string{"limits", "project-clear", "p1"}, http.MethodDelete, "/api/v1/projects/p1/quota", ""},
		{"mail restore", []string{"mailtools", "template-restore", "welcome", "3"}, http.MethodPost, "/api/v1/mail/templates/welcome/versions/3/restore", ""},
		{"policy versions", []string{"policy-tools", "versions", "pol_1"}, http.MethodGet, "/api/v1/iam/policies/pol_1/versions", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotMethod, gotPath, gotBody string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				gotMethod, gotPath, gotBody = r.Method, r.URL.Path, string(b)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			}))
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			args := append(append([]string{}, tc.args...), "--api-url", srv.URL, "--token", "tok")
			if code := run("levelrail-cli", args, &stdout, &stderr, func(string) (string, bool) { return "", false }); code != exitOK {
				t.Fatalf("exit %d: %s", code, stderr.String())
			}
			if gotMethod != tc.wantMethod || gotPath != tc.wantPath {
				t.Fatalf("got %s %s, want %s %s", gotMethod, gotPath, tc.wantMethod, tc.wantPath)
			}
			if !strings.Contains(gotBody, tc.wantBody) {
				t.Fatalf("body %q lacks %q", gotBody, tc.wantBody)
			}
		})
	}
}

func TestRun_ParityWave1UnknownVerb(t *testing.T) {
	// Deleting an app login needs a typed confirmation, so only "databases users" offers it.
	for _, args := range [][]string{{"summary", "nope"}, {"summary", "app-login-delete", "db", "shop"}} {
		var stdout, stderr bytes.Buffer
		if code := run("levelrail-cli", args, &stdout, &stderr, func(string) (string, bool) { return "", false }); code != exitUsage {
			t.Fatalf("%v: exit %d, want %d", args, code, exitUsage)
		}
	}
}

func TestRun_AlertEmailSetSaysItNeedsRoot(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/instance" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"forbidden"}`))
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	args := []string{"mailtools", "alert-email-set", "--set", "enabled=true", "--api-url", srv.URL, "--token", "tok"}
	if code := run("levelrail-cli", args, &stdout, &stderr, func(string) (string, bool) { return "", false }); code != exitAPIError {
		t.Errorf("exit = %d, want %d", code, exitAPIError)
	}
	if !strings.Contains(stderr.String(), "needs a token with the root ability") {
		t.Errorf("message = %q, want it to name the root ability", stderr.String())
	}
}
