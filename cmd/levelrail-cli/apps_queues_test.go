package main

import (
	"strings"
	"testing"
)

func TestAppsQueuesPrintsUnknownAndUnreadable(t *testing.T) {
	srv := routeServer(t, map[string]any{"GET /api/v1/apps/web/queues": map[string]any{"databases": []any{
		map[string]any{"name": "cache", "state": "ok", "queues": []any{map[string]any{"name": "emails", "prefix": "bull", "waiting": 4, "active": nil}}},
		map[string]any{"name": "jobs", "state": "unreadable", "queues": []any{}},
	}}}, nil)
	out, _ := runCLIExpectOK(t, cliArgs(srv, "apps", "queues", "web"))
	for _, want := range []string{"emails", "?", "could not be read"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "jobs: no queues found") {
		t.Errorf("unreadable database shown as empty:\n%s", out)
	}
}
