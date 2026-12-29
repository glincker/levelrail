package mcptools

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestDataRecoveryReportTool(t *testing.T) {
	for name, found := range map[string]bool{"a run exists": true, "no run yet": false} {
		t.Run(name, func(t *testing.T) {
			session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v1/control-plane/rehydrate/report" {
					t.Errorf("unexpected request %s %q", r.Method, r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				if !found {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte(`{"error":"no rehydrate run has been started yet"}`))
					return
				}
				_ = json.NewEncoder(w).Encode(apiclient.RehydrateReport{
					ID: "rh_1", Mode: "run", State: "partial", Items: []apiclient.RehydrateItem{},
					Outcome: &apiclient.RehydrateOutcome{Final: true, Unknown: 1, Items: []apiclient.RehydrateOutcomeItem{{ID: "database/a", Result: "unknown"}}},
				})
			})
			res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_data_recovery_report", Arguments: map[string]any{}})
			if err != nil {
				t.Fatal(err)
			}
			var out dataRecoveryReportOutput
			decodeStructured(t, res, &out)
			if out.Found != found || (found && (out.Report.Outcome == nil || out.Report.Outcome.Unknown != 1)) {
				t.Errorf("output = %+v", out)
			}
		})
	}
}
