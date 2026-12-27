package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestEnvironmentsPromotionsListsFailureReasons(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[{"id":"prm_1","at":"2026-08-20T00:00:00Z","by":"ops","to_env":"env_b","apps":[{"app":"api","result":"blocked","reason":"app is protected: audit"}]}]}`))
	}))
	defer srv.Close()
	code, out, _ := runIaC([]string{"environments", "promotions", "env_b", "--token", "t", "--api-url", srv.URL}, nil)
	if code != exitOK || !strings.Contains(out, "prm_1: api blocked: app is protected: audit") {
		t.Fatalf("code = %d, out = %q", code, out)
	}
}

func TestEnvironmentsUndoPromotionDryRun(t *testing.T) {
	var gotBody atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody.Store(string(b))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"promotion_id":"prm_1","dry_run":true,"apps":[{"app":"web","from_image":"a:2","to_image":"a:1","result":"restore"}]}`))
	}))
	defer srv.Close()
	code, out, _ := runIaC([]string{"environments", "undo-promotion", "env_b", "prm_1", "--dry-run", "--token", "t", "--api-url", srv.URL}, nil)
	if code != exitOK || !strings.Contains(out, "a:1") {
		t.Fatalf("code = %d, out = %q", code, out)
	}
	if body, _ := gotBody.Load().(string); !strings.Contains(body, `"dry_run":true`) {
		t.Fatalf("request body = %q, want dry_run", body)
	}
}
