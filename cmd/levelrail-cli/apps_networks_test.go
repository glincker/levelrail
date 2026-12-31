package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppsNetworks(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/apps/web/networks" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"networks":[{"name":"lan","subnet":"172.28.5.0/24","status":"blocked"}],"blocked_reason":"subnet overlaps"}`))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "networks", "web", "--api-url", srv.URL})
	for _, want := range []string{"lan", "blocked", "172.28.5.0/24", "Blocked: subnet overlaps"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output missing %q:\n%s", want, stdout)
		}
	}
}
