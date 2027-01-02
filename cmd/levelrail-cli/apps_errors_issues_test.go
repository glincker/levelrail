package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsErrorsIssues(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/apps/web/issues" {
			_, _ = w.Write([]byte(`{"issues":[{"number":7,"url":"https://example.com/i/7","ref":"fp1"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"issues":[]}`))
	}))
	defer srv.Close()

	out, _ := runCLIExpectOK(t, []string{"apps", "errors", "issues", "web", "--api-url", srv.URL})
	if !strings.Contains(out, "#7") || !strings.Contains(out, "https://example.com/i/7") {
		t.Errorf("output = %q", out)
	}
	out, _ = runCLIExpectOK(t, []string{"apps", "errors", "issues", "quiet", "--api-url", srv.URL})
	if !strings.Contains(out, "no issues opened") {
		t.Errorf("empty output = %q", out)
	}
}
