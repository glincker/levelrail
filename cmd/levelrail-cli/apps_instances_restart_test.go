package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsInstancesRestart(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/apps/web/containers/0123456789ab/restart" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"0123456789ab","name":"web-aaaaaaaaaaaa"}`))
	}))
	t.Cleanup(srv.Close)

	stdout, _ := runCLIExpectOK(t, []string{"apps", "instances", "restart", "web", "0123456789ab", "--api-url", srv.URL})
	if !strings.Contains(stdout, "restarted web-aaaaaaaaaaaa of web") {
		t.Errorf("stdout = %q", stdout)
	}
}
