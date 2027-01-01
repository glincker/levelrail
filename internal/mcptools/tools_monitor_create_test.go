package mcptools

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestCreateMonitorPostsHTTPMonitor(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/monitors" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		var m apiclient.Monitor
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
			t.Error(err)
		}
		if m.Kind != "http" || m.URL != "https://example.test/health" || m.IntervalSeconds != 60 || m.TimeoutMS != 5000 {
			t.Errorf("body = %+v", m)
		}
		m.ID = "m1"
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(m)
	})
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "create_monitor",
		Arguments: map[string]any{"name": "web", "url": "https://example.test/health"}})
	if err != nil {
		t.Fatal(err)
	}
	var got monitorSummary
	decodeStructured(t, result, &got)
	if got.ID != "m1" || got.Target != "https://example.test/health" {
		t.Fatalf("got %+v", got)
	}
}
