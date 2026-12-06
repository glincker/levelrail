package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppsSecretsLeaks(t *testing.T) {
	var dismissed bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/apps/web/secret-leaks":
			_, _ = w.Write([]byte(`[{"id":"sl_1","app":"web","kind":"secret","name":"API_KEY","count":3,"first_seen":"2026-01-01T00:00:00Z","last_seen":"2026-01-02T00:00:00Z"}]`))
		case "/api/v1/apps/web/secret-leaks/sl_1/dismiss":
			dismissed = true
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	stdout, _ := runCLIExpectOK(t, []string{"apps", "secrets", "leaks", "web", "--api-url", srv.URL})
	if !strings.Contains(stdout, "API_KEY") || !strings.Contains(stdout, "sl_1") {
		t.Fatalf("stdout = %q", stdout)
	}
	runCLIExpectOK(t, []string{"apps", "secrets", "leaks", "web", "--dismiss", "sl_1", "--api-url", srv.URL})
	if !dismissed {
		t.Fatal("dismiss was not sent")
	}
}
