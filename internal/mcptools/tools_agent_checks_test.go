package mcptools

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func callAgentCheckTool(t *testing.T, method, path, reply, tool string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method || r.URL.Path != path {
			t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, path)
		}
		if reply == "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(reply))
	})
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestSmokeRunPostsAndReturnsRun(t *testing.T) {
	result := callAgentCheckTool(t, http.MethodPost, "/api/v1/apps/web/smoke-checks/run",
		`{"deploy_id":"d1","run":{"status":"failed","attempts":2}}`, "run_smoke_checks", map[string]any{"name": "web"})
	var got struct {
		DeployID string `json:"deploy_id"`
		Run      struct {
			Attempts int `json:"attempts"`
		} `json:"run"`
	}
	decodeStructured(t, result, &got)
	if got.DeployID != "d1" || got.Run.Attempts != 2 {
		t.Fatalf("got %+v", got)
	}
}

func TestNotificationTestAndRetryCallTheirRoutes(t *testing.T) {
	for _, tc := range []struct {
		tool, path, status string
		args               map[string]any
	}{
		{"test_notification_channel", "/api/v1/notification-channels/c1/test", "sent", map[string]any{"id": "c1"}},
		{"retry_notification_delivery", "/api/v1/notification-channels/c1/deliveries/d1/retry", "retried", map[string]any{"id": "c1", "delivery_id": "d1"}},
	} {
		var got notificationActionOutput
		decodeStructured(t, callAgentCheckTool(t, http.MethodPost, tc.path, "", tc.tool, tc.args), &got)
		if got.ChannelID != "c1" || got.Status != tc.status {
			t.Errorf("%s got %+v", tc.tool, got)
		}
	}
}

func TestAlertDefaultListAndSet(t *testing.T) {
	var list []map[string]any
	result := callAgentCheckTool(t, http.MethodGet, "/api/v1/alert-defaults", `[{"id":"disk","enabled":true}]`, "list_default_alerts", nil)
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &list); err != nil || len(list) != 1 || list[0]["id"] != "disk" {
		t.Fatalf("list = %s, err %v", raw, err)
	}
	var got struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	decodeStructured(t, callAgentCheckTool(t, http.MethodPut, "/api/v1/alert-defaults/disk", `{"id":"disk","enabled":false}`,
		"set_default_alert", map[string]any{"id": "disk", "enabled": false}), &got)
	if got.ID != "disk" || got.Enabled {
		t.Fatalf("got %+v", got)
	}
}

func TestAlertDefaultAndSmokeAbilitiesMatchRoutes(t *testing.T) {
	for tool, want := range map[string]string{
		"run_smoke_checks":            abilityDeploy,
		"set_default_alert":           abilityRoot,
		"test_notification_channel":   abilityWrite,
		"retry_notification_delivery": abilityWrite,
	} {
		m, ok := Lookup(tool)
		if !ok || !slices.Contains(requiredAbilities(tool, m), want) {
			t.Errorf("%s abilities = %v, want %s", tool, requiredAbilities(tool, m), want)
		}
	}
}
