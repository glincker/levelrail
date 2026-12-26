package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStackSync_ApplyHeld(t *testing.T) {
	var posts []map[string]string
	moved := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"webhook_secret_set":true,"status":{"commit":"abc123","plan_hash":"h1","pending":true,"counts":{"create":2}}}`))
			return
		}
		var body map[string]string
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		posts = append(posts, body)
		if moved {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"the held commit moved","code":"plan_stale"}`))
			return
		}
		_, _ = w.Write([]byte(`{"commit":"abc123","applied_commit":"abc123","pending":false,"revision":3}`))
	}))
	defer srv.Close()

	code, out, e := runIaC([]string{"stack", "sync", "apply", "infra", "--api-url", srv.URL}, nil)
	if code == exitOK || len(posts) != 0 || !strings.Contains(out+e, "create 2") || !strings.Contains(out+e, "--yes") {
		t.Fatalf("without --yes = %d posts %v %s %s", code, posts, out, e)
	}
	code, out, e = runIaC([]string{"stack", "sync", "apply", "infra", "--yes", "--api-url", srv.URL}, nil)
	if code != exitOK || len(posts) != 1 || posts[0]["apply_commit"] != "abc123" || posts[0]["plan_hash"] != "h1" || !strings.Contains(out, "applied commit abc123") {
		t.Fatalf("apply = %d posts %v %s %s", code, posts, out, e)
	}
	moved = true
	code, out, e = runIaC([]string{"stack", "sync", "apply", "infra", "--yes", "--api-url", srv.URL}, nil)
	if code == exitOK || !strings.Contains(e, "refresh again") {
		t.Fatalf("moved = %d %s %s", code, out, e)
	}
}
