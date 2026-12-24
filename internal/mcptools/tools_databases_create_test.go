package mcptools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestCreateDatabaseTool(t *testing.T) {
	tests := []struct {
		name        string
		args        map[string]any
		wantVersion string
		wantErr     string
	}{
		{"engine default", map[string]any{"name": "main", "engine": "postgres"}, "17", ""},
		{"explicit version", map[string]any{"name": "main", "engine": "postgres", "version": "16"}, "16", ""},
		{"unknown engine", map[string]any{"name": "main", "engine": "nosuch"}, "", "list_database_engines"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var created apiclient.DatabaseResource
			session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodPost && r.URL.Path == "/api/v1/databases" {
					_ = json.NewDecoder(r.Body).Decode(&created)
					_ = json.NewEncoder(w).Encode(created)
					return
				}
				_, _ = w.Write([]byte(`[{"id":"postgres","label":"PostgreSQL","default_version":"17"}]`))
			})
			res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "create_database", Arguments: tc.args})
			if err != nil {
				t.Fatal(err)
			}
			if text := toolResultText(res); res.IsError != (tc.wantErr != "") || !strings.Contains(text, tc.wantErr) {
				t.Fatalf("result = %s, want error %q", text, tc.wantErr)
			}
			if created.Version != tc.wantVersion {
				t.Errorf("created version = %q, want %q", created.Version, tc.wantVersion)
			}
		})
	}
	if m, ok := Lookup("create_database"); !ok || m.Class != ClassMutate {
		t.Errorf("create_database must be a mutating tool so agent modes gate it: %+v", m)
	}
}
