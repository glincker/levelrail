package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEventsTailFilters(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/events/changes" {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(": connected\n\nevent: ping\ndata: {\"heartbeat_ms\":20000}\n\n" +
			`data: {"topics":["apps"],"events":[{"type":"apps.deploy","resource_id":"web","status":200},{"type":"apps.deploy","resource_id":"api","status":200}]}` + "\n\n"))
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	code := runEvents("lr", []string{"tail", "--app", "web", "--json", "--api-url", srv.URL, "--token", "t"}, &stdout, &stderr, func(string) (string, bool) { return "", false })
	if code != exitOK {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	if got := strings.TrimSpace(stdout.String()); got != `{"type":"apps.deploy","resource_id":"web","status":200}` {
		t.Fatalf("stdout = %q", got)
	}
}
