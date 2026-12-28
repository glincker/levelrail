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

func TestDrainNodeReportsAsyncDrain(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/nodes/n1/drain" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(apiclient.NodeDrainResource{ID: "d1", NodeID: "n1", Status: "running", Blocked: []apiclient.DrainBlocked{}, Moves: []apiclient.NodeMoveResource{}})
	})
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "drain_node", Arguments: map[string]any{"id": "n1"}})
	if err != nil {
		t.Fatal(err)
	}
	var got drainNodeResult
	decodeStructured(t, result, &got)
	if got.ID != "d1" || got.Status != "running" || !strings.Contains(got.Note, "poll") {
		t.Fatalf("got %+v", got)
	}
}

func TestAlertRuleToolsBlankNotifyURL(t *testing.T) {
	rule := apiclient.AlertRuleResource{ID: "r1", Name: "cpu", NotifyURL: "https://hooks.example.test/secret-part"}
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(rule)
			return
		}
		_ = json.NewEncoder(w).Encode([]apiclient.AlertRuleResource{rule})
	})
	for name, args := range map[string]map[string]any{
		"create_alert_rule": {"app": "web", "name": "cpu", "kind": "crashloop"},
		"list_alert_rules":  {"name": "web"},
	} {
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(result)
		if result.IsError || strings.Contains(string(b), "secret-part") || !strings.Contains(string(b), "r1") {
			t.Errorf("%s result = %s", name, b)
		}
	}
}
