package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStackDrift_RestoreHint(t *testing.T) {
	for status, want := range map[string]string{
		"applied": "stack rollback shop 4 --yes",
		"failed":  "pick the last applied revision",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "shop", "latest_revision": 4, "latest_status": status,
				"drift": map[string]any{"status": "drifted", "checked_at": "2026-11-07T10:00:00Z"}})
		}))
		code, out, e := runIaC([]string{"stack", "drift", "shop", "--api-url", srv.URL}, nil)
		srv.Close()
		if code != exitValidation || !strings.Contains(out, want) {
			t.Fatalf("%s: code=%d out=%s err=%s", status, code, out, e)
		}
	}
}
