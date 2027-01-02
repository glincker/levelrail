package mcptools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestComposeChoiceToolsNeverOpenAPort(t *testing.T) {
	var sent atomic.Int32
	session := newTestSession(t, func(w http.ResponseWriter, _ *http.Request) {
		sent.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	})
	for _, bind := range []string{"public", "lan"} {
		choices := []map[string]any{{"service": "db", "container_port": 5432, "protocol": "tcp", "mode": "keep", "host_port": 5432, "bind": bind}}
		for tool, args := range map[string]map[string]any{
			"preview_compose":     {"compose": "services: {}", "choices": choices},
			"deploy_compose":      {"name": "shop", "compose": "services: {}", "choices": choices},
			"set_compose_choices": {"name": "shop", "choices": choices, "confirm": true},
		} {
			res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
			if err != nil || !res.IsError {
				t.Errorf("%s accepted bind %q: %v", tool, bind, err)
			}
		}
	}
	if n := sent.Load(); n != 0 {
		t.Errorf("sent %d requests", n)
	}
}

func TestDeployComposeChoicesNeedServerSupport(t *testing.T) {
	var deployed atomic.Bool
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/compose/preview" {
			deployed.Store(true)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"valid":true,"services":[]}`))
	})
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "deploy_compose", Arguments: map[string]any{
		"name": "shop", "compose": "services: {}",
		"choices": []map[string]any{{"service": "db", "container_port": 5432, "protocol": "tcp", "mode": "skip"}},
	}})
	if err != nil || !res.IsError || deployed.Load() {
		t.Errorf("err = %v, deployed = %v", err, deployed.Load())
	}
}

func TestGetComposeChoicesReadsSavedChoices(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/apps/shop/compose/choices" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"service":"db","container_port":5432,"protocol":"tcp","mode":"skip"}]}`))
	})
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_compose_choices", Arguments: map[string]any{"name": "shop"}})
	if err != nil || res.IsError {
		t.Fatalf("call failed: %v %+v", err, res)
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"service":"db"`) || !strings.Contains(string(raw), `"mode":"skip"`) {
		t.Errorf("choices = %s", raw)
	}
}
