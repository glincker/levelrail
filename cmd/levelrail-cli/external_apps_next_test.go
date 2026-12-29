package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExternalAppsGetPrintsNextSteps(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"name":"blog","status":"running","containers":[{"name":"blog-web"}]}`))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"external-apps", "get", "blog", "--api-url", srv.URL})
	for _, want := range []string{"--target container:blog-web:PORT", "external-apps volumes blog", "Not done:"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("get %q lacks %q", stdout, want)
		}
	}
	stdout, _ = runCLIExpectOK(t, []string{"external-apps", "get", "blog", "--json", "--api-url", srv.URL})
	if strings.Contains(stdout, "Not done:") {
		t.Errorf("json output carries prose: %q", stdout)
	}
}
