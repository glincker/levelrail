package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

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
