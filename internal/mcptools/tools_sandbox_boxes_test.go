package mcptools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// An agent must never pass the override for a box not created here.
func TestSandboxToolsSendNoConfirm(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	session := newTestSessionWithOptions(t, Options{Mode: ModeFull, AllowWrite: true}, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		mu.Lock()
		queries = append(queries, r.URL.RawQuery)
		mu.Unlock()
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	})
	for action, args := range map[string]map[string]any{
		"exec":   {"box": "b", "command": "true"},
		"pause":  {"box": "b"},
		"resume": {"box": "b"},
		"fork":   {"box": "b", "name": "c"},
		"delete": {"box": "b"},
		"create": {"name": "c", "snapshot_id": "s1"},
	} {
		args["action"], args["account"] = action, "a"
		res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "manage_sandbox", Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %+v", action, err, res)
		}
	}
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_sandbox", Arguments: map[string]any{"view": "logs", "account": "a", "box": "b"}})
	if err != nil || res.IsError {
		t.Fatalf("logs: %v %+v", err, res)
	}
	// Saving a snapshot bills storage with no way to delete it here.
	if res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "manage_sandbox", Arguments: map[string]any{"action": "save_snapshot", "account": "a", "box": "b", "name": "s"}}); err == nil && !res.IsError {
		t.Fatal("save_snapshot is accepted")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(queries) != 7 {
		t.Fatalf("requests = %d, want 7", len(queries))
	}
	for _, q := range queries {
		if q != "" {
			t.Errorf("query %q sent", q)
		}
	}
}

func TestCreateSandboxBoxFromSnapshot(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	session := newTestSessionWithOptions(t, Options{Mode: ModeFull, AllowWrite: true}, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	})
	call := func(args map[string]any) bool {
		res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "manage_sandbox", Arguments: args})
		return err == nil && !res.IsError
	}
	if !call(map[string]any{"action": "create", "account": "a", "name": "c", "snapshot_id": "s1"}) {
		t.Fatal("create from a snapshot failed")
	}
	if call(map[string]any{"action": "create", "account": "a", "name": "c", "snapshot_id": "s1", "template_id": "t"}) {
		t.Fatal("snapshot with template was accepted")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 1 || !strings.Contains(bodies[0], `"snapshot_id":"s1"`) {
		t.Fatalf("bodies = %v", bodies)
	}
}
