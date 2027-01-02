package mcptools

import (
	"net/http"
	"strings"
	"testing"
)

func TestPlanReleaseTools(t *testing.T) {
	replies := map[string]string{
		"/api/v1/apps/web":                         `{"name":"web","image":"a:2"}`,
		"/api/v1/apps/web/deploys/d1":              `{"id":"d1","image":"a:1","status":"succeeded"}`,
		"/api/v1/apps/web/deploy-freeze":           `{"frozen":false}`,
		"/api/v1/apps/web/canary":                  `{"active":true,"image":"a:3","weight":10}`,
		"/api/v1/apps/web/loadbalancer":            `{"configured":false}`,
		"/api/v1/apps/web/scheduled-tasks/t1":      `{"id":"t1","command":["./prune"],"last_run_status":"succeeded"}`,
		"/api/v1/apps/web/domains/x.io/well-known": `{"files":[]}`,
	}
	tests := []struct {
		tool        string
		args        map[string]any
		want        []string
		wantBlocked bool
	}{
		{"rollback_app_to_deploy", map[string]any{"name": "web", "deploy_id": "d1"}, []string{"a:1", "a:2"}, false},
		{"start_canary", map[string]any{"name": "web", "image": "a:4", "weight": 5}, []string{"already running"}, true},
		{"promote_canary", map[string]any{"name": "web"}, []string{"a:3", "a:2"}, false},
		{"abort_canary", map[string]any{"name": "web"}, []string{"a:3 at 10%"}, false},
		{"clear_app_load_balancer", map[string]any{"name": "web"}, []string{"no change"}, false},
		{"run_scheduled_task", map[string]any{"name": "web", "id": "t1"}, []string{"./prune", "unknown"}, false},
		{"delete_domain_wellknown_file", map[string]any{"name": "web", "domain": "x.io", "file": "security.txt"}, []string{"no change"}, false},
	}
	for _, tc := range tests {
		t.Run(tc.tool, func(t *testing.T) {
			rec := &callRecorder{}
			s := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
				rec.record(r)
				body, ok := replies[r.URL.Path]
				if !ok {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(body))
			})
			got := callPlan(t, s, tc.tool, tc.args)
			if !got.Plannable || got.Executed || got.Blocked != tc.wantBlocked {
				t.Fatalf("flags wrong: %+v", got)
			}
			text := mustJSON(t, got)
			for _, w := range tc.want {
				if !strings.Contains(text, w) {
					t.Errorf("plan lacks %q: %s", w, text)
				}
			}
			for _, c := range rec.snapshot() {
				if c.method != http.MethodGet {
					t.Errorf("plan made a mutating call: %s %s", c.method, c.path)
				}
			}
		})
	}
}
