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

func TestGetMigrationRehearsalReadsAndMasks(t *testing.T) {
	run := apiclient.MigrationRehearsal{ID: "r1", App: "web", Status: "failed", Output: "connect password=hunter2secret failed"}
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, the tool must only read", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/apps/web/migration-rehearsals/r1" {
			_ = json.NewEncoder(w).Encode(run)
			return
		}
		_ = json.NewEncoder(w).Encode(apiclient.MigrationRehearsalList{Rehearsals: []apiclient.MigrationRehearsal{run}, Databases: []string{"db"}})
	})
	for _, args := range []map[string]any{{"name": "web", "id": "r1"}, {"name": "web"}} {
		res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_migration_rehearsal", Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError || !strings.Contains(string(b), "r1") {
			t.Fatalf("args %v: result = %s", args, b)
		}
		if strings.Contains(string(b), "hunter2secret") {
			t.Errorf("args %v: secret not masked: %s", args, b)
		}
	}
}

func TestGetMigrationRehearsal_Surface403(t *testing.T) {
	assertToolsSurface403(t, []toolCase{{tool: "get_migration_rehearsal", args: map[string]any{"name": "web"}}})
}
