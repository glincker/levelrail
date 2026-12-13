package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_PipelinesCacheShowAndClear(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodDelete {
			_, _ = w.Write([]byte(`{"app":"web","removed":2,"freed_bytes":30}`))
			return
		}
		_, _ = w.Write([]byte(`{"app":"web","entries":[{"family":"deps","key":"abcdef0123456789","size_bytes":10,"updated_at":"2026-11-28T00:00:00Z"}],"total_bytes":10}`))
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	if got := run("cli", []string{"pipelines", "cache", "web", "--api-url", srv.URL}, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("show: exit %d %q", got, stderr.String())
	}
	if !strings.Contains(stdout.String(), "deps") || !strings.Contains(stdout.String(), "abcdef012345") {
		t.Errorf("show stdout = %q", stdout.String())
	}
	stdout.Reset()
	if got := run("cli", []string{"pipelines", "cache", "web", "--api-url", srv.URL, "--clear", "--json"}, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("clear: exit %d %q", got, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"removed"`) {
		t.Errorf("clear json = %q", stdout.String())
	}
	if strings.Join(calls, "|") != "GET /api/v1/apps/web/pipeline-cache|DELETE /api/v1/apps/web/pipeline-cache" {
		t.Fatalf("calls = %v", calls)
	}
}

func TestRun_PipelinesCacheVolumesListAndPrune(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`{"dry_run":true,"limit_bytes":100,"total_bytes":300,"removed":[{"name":"t-plcache-a","size_bytes":200}],"freed_bytes":200,"over_bytes":0}`))
			return
		}
		_, _ = w.Write([]byte(`{"volumes":[{"name":"t-plcache-a","size_bytes":200,"in_use":false,"created_at":"2026-01-01"}],"total_bytes":200}`))
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	if got := run("cli", []string{"pipelines", "cache-volumes", "--api-url", srv.URL}, &stdout, &stderr, envMap()); got != exitOK || !strings.Contains(stdout.String(), "t-plcache-a") {
		t.Fatalf("list: exit %d %q %q", got, stdout.String(), stderr.String())
	}
	stdout.Reset()
	if got := run("cli", []string{"pipelines", "cache-volumes", "--prune", "--api-url", srv.URL}, &stdout, &stderr, envMap()); got != exitOK || !strings.Contains(stdout.String(), "would remove t-plcache-a") {
		t.Fatalf("prune: exit %d %q %q", got, stdout.String(), stderr.String())
	}
	if strings.Join(calls, "|") != "GET /api/v1/pipelines/cache-volumes|POST /api/v1/pipelines/cache-volumes/prune" {
		t.Fatalf("calls = %v", calls)
	}
}
