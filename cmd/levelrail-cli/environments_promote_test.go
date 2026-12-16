package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestEnvironmentsPromoteDryRunSendsNoPost(t *testing.T) {
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"project_id":"p","apps":[{"source_app":"web-staging","target_app":"web-production","from_image":"a:2","to_image":"a:1","status":"changed"}],"changed":1}`))
	}))
	defer srv.Close()
	base := []string{"environments", "promote", "p", "--from", "e1", "--to", "e2", "--token", "t", "--api-url", srv.URL}
	code, out, _ := runIaC(append(base, "--dry-run"), nil)
	if code != exitOK || !strings.Contains(out, "web-production") {
		t.Fatalf("dry-run code = %d, out = %q", code, out)
	}
	if posts.Load() != 0 {
		t.Fatalf("dry-run sent %d POST requests, want 0", posts.Load())
	}
	if code, _, _ := runIaC(append(base, "--dry-run", "--wait"), nil); code == exitOK || posts.Load() != 0 {
		t.Fatalf("--dry-run with --wait must be a usage error, code = %d", code)
	}
}
