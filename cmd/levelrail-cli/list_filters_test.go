package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_ListFilters(t *testing.T) {
	const history = `[{"id":"ok1","status":"succeeded"},{"id":"bad1","status":"failed"}]`
	tests := []struct {
		name, body, keep, drop string
		args                   []string
	}{
		{"domains q", `[{"domain":"a.example.com","service_name":"web"},{"domain":"b.example.com","service_name":"api"}]`, "a.example.com", "b.example.com", []string{"domains", "list", "--q", "A.EX"}},
		{"domains service", `[{"domain":"a.example.com","service_name":"web"},{"domain":"b.example.com","service_name":"api"}]`, "b.example.com", "a.example.com", []string{"domains", "list", "--service", "api"}},
		{"apps image", `[{"name":"web","image":"nginx:1"},{"name":"worker","image":"busybox:1"}]`, "web", "worker", []string{"apps", "list", "--q", "nginx"}},
		{"databases engine", `[{"name":"main","engine":"postgres"},{"name":"cache","engine":"redis"}]`, "cache", "main", []string{"databases", "list", "--engine", "redis"}},
		{"registry q", `[{"id":"1","name":"ghcr-bot"},{"id":"2","name":"hub-bot"}]`, "ghcr-bot", "hub-bot", []string{"registry-credentials", "list", "--q", "ghcr"}},
		{"restores status", history, "bad1", "ok1", []string{"backups", "restores", "db", "--status", "FAILED"}},
		{"pitr restores status", history, "bad1", "ok1", []string{"pitr", "restores", "db", "--status", "failed"}},
		{"clone restores status", history, "bad1", "ok1", []string{"backups", "clone-restores", "db", "--status", "failed"}},
		{"volume backups status", history, "bad1", "ok1", []string{"app-volume-backups", "list", "web", "data", "--status", "failed"}},
		{"tags unused", `[{"id":"1","name":"dead"},{"id":"2","name":"live","app_count":1}]`, "dead", "live", []string{"tags", "list", "--unused"}},
		{"projects q", `[{"id":"p1","name":"shop"},{"id":"p2","name":"blog"}]`, "shop", "blog", []string{"apps", "projects", "list", "--q", "sho"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()
			for _, extra := range [][]string{nil, {"--json"}} {
				args := append(append(append([]string{}, tt.args...), "--api-url", srv.URL), extra...)
				stdout, _ := runCLIExpectOK(t, args)
				if !strings.Contains(stdout, tt.keep) || strings.Contains(stdout, tt.drop) {
					t.Errorf("%v: want %q and not %q, got %q", extra, tt.keep, tt.drop, stdout)
				}
			}
		})
	}
}

func TestRun_RegistryCredentialsList_Expiry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"1","name":"old","expires_at":"2026-01-02T00:00:00Z","expiry_status":"expired"}]`))
	}))
	defer srv.Close()
	stdout, _ := runCLIExpectOK(t, []string{"registry-credentials", "list", "--api-url", srv.URL})
	if !strings.Contains(stdout, "2026-01-02 (EXPIRED)") {
		t.Errorf("expired credential not marked: %q", stdout)
	}
}

func TestRun_DashboardOpen_Print(t *testing.T) {
	old := launchURL
	t.Cleanup(func() { launchURL = old })
	launchURL = func(context.Context, string) error { t.Error("--print opened a browser"); return nil }
	for group, name := range map[string]string{"databases": "main", "nodes": "n1"} {
		stdout, _ := runCLIExpectOK(t, []string{group, "open", name, "--print", "--api-url", "http://dash.example/"})
		if want := "http://dash.example/" + group + "/" + name; strings.TrimSpace(stdout) != want {
			t.Errorf("stdout = %q, want %q", stdout, want)
		}
	}
}
