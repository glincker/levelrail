package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsDeploysBudget(t *testing.T) {
	var method, path, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		method, path, body = r.Method, r.URL.Path, string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"app":"web","budget_seconds":90}`))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "deploys", "budget", "set", "--api-url", srv.URL, "web", "90s"})
	if method != http.MethodPut || path != "/api/v1/apps/web/deploy-budget" || !strings.Contains(body, `"budget_seconds":90`) {
		t.Fatalf("request = %s %s %s", method, path, body)
	}
	if !strings.Contains(stdout, "1m30s") {
		t.Errorf("stdout = %s", stdout)
	}
	if _, _ = runCLIExpectOK(t, []string{"apps", "deploys", "budget", "get", "--api-url", srv.URL, "web"}); method != http.MethodGet {
		t.Errorf("method = %s", method)
	}
}
