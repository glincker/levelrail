package mcptools

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestCopyAlertRulesPassesDryRun(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Targets []string `json:"targets"`
			DryRun  bool     `json:"dry_run"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/apps/web/alerts/copy" || !body.DryRun || len(body.Targets) != 1 {
			t.Errorf("request = %s %s %+v", r.Method, r.URL.Path, body)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.CopyAlertRulesResult{DryRun: true, Results: []apiclient.CopyAlertRulesTarget{{App: "api", Added: []string{"cpu"}}}})
	})
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "copy_alert_rules", Arguments: map[string]any{"name": "web", "targets": []string{"api"}, "dry_run": true}})
	if err != nil {
		t.Fatal(err)
	}
	var got apiclient.CopyAlertRulesResult
	decodeStructured(t, result, &got)
	if !got.DryRun || len(got.Results) != 1 || got.Results[0].App != "api" {
		t.Fatalf("got %+v", got)
	}
}
