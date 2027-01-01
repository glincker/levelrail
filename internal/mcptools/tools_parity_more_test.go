package mcptools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestParityMoreReadTools(t *testing.T) {
	const domain = "/api/v1/apps/web/domains/a.example.com/"
	bodies := map[string]string{
		"/api/v1/apps-feature-flags":         `{"apps":{"web":[{"id":"f1","key":"beta"}]}}`,
		"/api/v1/apps/web/image-history":     `{"app":"web","points":null}`,
		domain + "key-gate":                  `{"domain":"a.example.com","enabled":true}`,
		domain + "api-keys":                  `[]`,
		"/api/v1/databases/pg/schema/export": "# users",
	}
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		body, ok := bodies[r.URL.Path]
		if !ok || r.Method != http.MethodGet {
			t.Errorf("unexpected %s %q", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(body))
	})

	for _, tc := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"list_feature_flags", map[string]any{}, `"service_name":"web"`},
		{"get_app_image_history", map[string]any{"name": "web"}, `"points":[]`},
		{"get_domain_api_keys", map[string]any{"name": "web", "domain": "a.example.com"}, `"keys":[]`},
		{"get_database_schema", map[string]any{"name": "pg"}, `# users`},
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
