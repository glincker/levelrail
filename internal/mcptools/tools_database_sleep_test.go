package mcptools

import (
	"context"
	"io"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestDatabaseSleepToolsCallTheirRoutes(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	session := newTestSessionWithOptions(t, Options{Mode: ModeFull, AllowWrite: true}, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"name":"pg","blockers":[]}`))
	})
	call := func(name string, args map[string]any) bool {
		res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
		return err == nil && !res.IsError
	}
	if !call("get_database_sleep", map[string]any{"name": "pg"}) ||
		!call("set_database_sleep", map[string]any{"name": "pg", "action": "now"}) ||
		!call("set_database_sleep", map[string]any{"name": "pg", "action": "wake"}) {
		t.Fatal("a database sleep tool failed")
	}
	if call("set_database_sleep", map[string]any{"name": "pg", "action": "delete"}) {
		t.Fatal("an unknown action was accepted")
	}
	mu.Lock()
	defer mu.Unlock()
	for _, want := range []string{"GET /api/v1/databases/pg/sleep", "POST /api/v1/databases/pg/sleep/now", "POST /api/v1/databases/pg/sleep/wake"} {
		if !slices.Contains(seen, want) {
			t.Errorf("missing %s in %v", want, seen)
		}
	}
}
