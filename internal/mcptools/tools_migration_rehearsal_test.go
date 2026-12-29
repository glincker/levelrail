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

func TestRehearseMigrationSendsNoCommand(t *testing.T) {
	var body map[string]any
	var path string
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.Method + " " + r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.MigrationRehearsal{ID: "r2", Status: "copying"})
	})
	var out rehearseMigrationOutput
	decodeStructured(t, call(t, session, "rehearse_migration", map[string]any{"name": "web", "database": "main"}), &out)
	if path != "POST /api/v1/apps/web/migration-rehearsals" || out.ID != "r2" {
		t.Fatalf("path %q, out %+v", path, out)
	}
	if len(body) != 1 || body["database"] != "main" {
		t.Fatalf("body = %v, want only the database", body)
	}
	res := call(t, session, "rehearse_migration", map[string]any{"name": "web", "command": "rm -rf /data"})
	if !res.IsError {
		t.Fatal("a command field must be rejected")
	}
}

func TestRehearseMigration_Surface403(t *testing.T) {
	assertToolsSurface403(t, []toolCase{{tool: "rehearse_migration", args: map[string]any{"name": "web"}}})
}
