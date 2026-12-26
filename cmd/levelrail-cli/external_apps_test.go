package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExternalAppsShowNextCommandAndSkippedFolders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := `[{"name":"blog","status":"stopped"},{"name":"gone","status":"missing"}]`
		if strings.HasSuffix(r.URL.Path, "/volumes") {
			body = `[{"name":"","path":"/config","source":"/volume1/blog","skipped":true,"backups":[]}]`
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"external-apps", "list", "--api-url", srv.URL})
	for _, want := range []string{"external-apps start blog", "external-apps release gone"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("list %q lacks %q", stdout, want)
		}
	}
	stdout, _ = runCLIExpectOK(t, []string{"external-apps", "volumes", "blog", "--api-url", srv.URL})
	if !strings.Contains(stdout, "/volume1/blog -> /config") || strings.Contains(stdout, "never backed up") {
		t.Errorf("volumes = %q", stdout)
	}
}
