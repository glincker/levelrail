package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLogsVolume_PrintsBusyBuckets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/logs/volume" || r.URL.Query().Get("app") != "web" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"bucket_seconds":60,"total":3,"apps_searched":1,"buckets":[` +
			`{"start":"2026-12-30T10:00:00Z","total":0,"levels":{}},` +
			`{"start":"2026-12-30T10:01:00Z","total":3,"levels":{"error":2}}]}`))
	}))
	defer srv.Close()

	out, _ := runCLIExpectOK(t, []string{"logs", "volume", "--app", "web", "--api-url", srv.URL})
	if !strings.Contains(out, "2026-12-30T10:01:00Z") || strings.Contains(out, "10:00:00Z") {
		t.Errorf("output = %q, want only the busy bucket", out)
	}
}
