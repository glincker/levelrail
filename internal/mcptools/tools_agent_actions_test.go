package mcptools

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestAgentActionToolRoutes(t *testing.T) {
	var calls []string
	var put string
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPut {
			b, _ := io.ReadAll(r.Body)
			put = string(b)
		}
		body := `{"id":"x","target_id":"t1","schedule":"0 3 * * *","retain":7}`
		if r.URL.Path == "/api/v1/recently-deleted" {
			body = `[]`
		}
		_, _ = io.WriteString(w, body)
	})
	cases := []struct {
		tool string
		args map[string]any
		want string
	}{
		{"list_recently_deleted", map[string]any{}, "GET /api/v1/recently-deleted"},
		{"restore_recently_deleted", map[string]any{"kind": "app", "name": "web"}, "POST /api/v1/recently-deleted/app/web/restore"},
		{"set_volume_backup_schedule", map[string]any{"name": "web", "volume": "data", "schedule": "0 3 * * *"}, "PUT /api/v1/apps/web/volumes/data/backup-schedule"},
	}
	for _, tt := range cases {
		if res := call(t, session, tt.tool, tt.args); res.IsError {
			t.Fatalf("%s: %s", tt.tool, toolResultText(res))
		}
		if got := calls[len(calls)-1]; got != tt.want {
			t.Errorf("%s called %q, want %q", tt.tool, got, tt.want)
		}
	}
	if !strings.Contains(put, `"schedule":"0 3 * * *"`) || !strings.Contains(put, `"target_id":"t1"`) || !strings.Contains(put, `"retain":7`) {
		t.Errorf("volume schedule body = %s", put)
	}
	if !strings.Contains(put, `"keep_retention":true`) {
		t.Errorf("volume schedule body = %s, want keep_retention", put)
	}
}
