package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsFleetViews(t *testing.T) {
	var gotMethod, gotPath, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery = r.Method, r.URL.Path, r.URL.RawQuery
		switch {
		case strings.HasSuffix(r.URL.Path, "/sleep/overview"):
			_, _ = w.Write([]byte(`{"enabled":1,"sleeping":1,"eligible":2,"apps":[{"name":"web","enabled":true,"sleeping":true,"idle_minutes":30}]}`))
		case strings.HasSuffix(r.URL.Path, "/git-sources"):
			_, _ = w.Write([]byte(`[{"service_name":"web","repo_url":"https://example.com/r.git","branch":"main"}]`))
		case strings.HasSuffix(r.URL.Path, "/access/search"):
			_, _ = w.Write([]byte(`{"records":[{"status":502,"method":"GET","host":"h","path":"/p","duration_ms":3}]}`))
		default:
			_, _ = w.Write([]byte(`{"id":"d1"}`))
		}
	}))
	t.Cleanup(srv.Close)

	for _, tc := range []struct {
		args               []string
		method, path, want string
		query              string
	}{
		{[]string{"apps", "sleep", "overview"}, http.MethodGet, "/api/v1/apps/sleep/overview", "asleep", ""},
		{[]string{"apps", "git-sources"}, http.MethodGet, "/api/v1/apps/git-sources", "https://example.com/r.git", ""},
		{[]string{"apps", "access-search", "web", "--status", "5xx"}, http.MethodGet, "/api/v1/apps/web/access/search", "502", "status=5xx"},
		{[]string{"rollout", "abort", "web"}, http.MethodPost, "/api/v1/apps/web/rollout/abort", "rollout aborted", ""},
	} {
		var stdout, stderr bytes.Buffer
		args := append(append([]string{}, tc.args...), "--token", "t", "--api-url", srv.URL)
		if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != exitOK {
			t.Fatalf("%v: exit = %d (stderr=%q)", tc.args, got, stderr.String())
		}
		if gotMethod != tc.method || gotPath != tc.path || gotQuery != tc.query || !strings.Contains(stdout.String(), tc.want) {
			t.Errorf("%v: %s %s?%s out=%q, want %s %s?%s containing %q", tc.args, gotMethod, gotPath, gotQuery, stdout.String(), tc.method, tc.path, tc.query, tc.want)
		}
	}
}
