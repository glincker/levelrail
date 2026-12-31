package mcptools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestParityReadTools(t *testing.T) {
	bodies := map[string]string{
		"/api/v1/delivery-failures":                 `{"window":"24h","reasons":null}`,
		"/api/v1/apps-quiet":                        `{"days":30,"apps":null}`,
		"/api/v1/apps/api/deploy-log-search":        `{"app":"api","query":"boom","matches":null}`,
		"/api/v1/databases/pg/report":               `{"database":"pg","engine":"postgres"}`,
		"/api/v1/databases/pg/backup-days":          `{"database":"pg","days":null}`,
		"/api/v1/databases/pg/restore-estimate":     `{"database":"pg","known":false}`,
		"/api/v1/apps/api/queues":                   `{"databases":[{"name":"cache","state":"ok","queues":null}]}`,
		"/api/v1/apps/api/queues/cache/mail/failed": `{"database":"cache","queue":"mail","jobs":null}`,
	}
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		body, ok := bodies[r.URL.Path]
		if !ok || r.Method != http.MethodGet {
			t.Errorf("unexpected %s %q", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})

	for _, tc := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"get_delivery_failures", map[string]any{}, `"reasons":[]`},
		{"list_quiet_apps", map[string]any{}, `"apps":[]`},
		{"search_deploy_logs", map[string]any{"app": "api", "query": "boom"}, `"matches":[]`},
		{"get_database_report", map[string]any{"name": "pg"}, `"engine":"postgres"`},
		{"get_database_backup_days", map[string]any{"name": "pg"}, `"days":[]`},
		{"get_database_restore_estimate", map[string]any{"name": "pg"}, `"known":false`},
		{"list_app_queues", map[string]any{"app": "api"}, `"queues":[]`},
		{"list_app_queue_failures", map[string]any{"app": "api", "database": "cache", "queue": "mail"}, `"jobs":[]`},
	} {
		res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tc.tool, Arguments: tc.args})
		if err != nil {
			t.Fatalf("%s CallTool error = %v", tc.tool, err)
		}
		got, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatalf("%s marshal: %v", tc.tool, err)
		}
		if res.IsError || !strings.Contains(string(got), tc.want) {
			t.Errorf("%s = %s, want %s", tc.tool, got, tc.want)
		}
		if m, ok := Lookup(tc.tool); !ok || m.Class != ClassRead {
			t.Errorf("%s is not classified as a read", tc.tool)
		}
	}
}
