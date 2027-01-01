package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsRollback_HistoryReadFailureIsNamed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method != http.MethodGet:
			t.Errorf("unexpected write %s %s", r.Method, r.URL.Path)
		case strings.HasSuffix(r.URL.Path, "/images"):
			_, _ = w.Write([]byte(`[{"tag":"shop/web:aaa"}]`))
		default:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"boom"}`))
		}
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "rollback", "web", "--image", "shop/web:old", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got == exitOK {
		t.Fatalf("exit = %d, want non-zero", got)
	}
	if !strings.Contains(stderr.String(), "could not read the deploy history") || strings.Contains(stderr.String(), "not in its deploy history") {
		t.Errorf("stderr = %q, want the read error", stderr.String())
	}
}
