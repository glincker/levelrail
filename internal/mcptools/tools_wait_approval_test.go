package mcptools

import (
	"context"
	"net/http"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestWaitForDeployApproval(t *testing.T) {
	t.Setenv(EnvWaitInterval, "1")
	for _, tc := range []struct {
		status string
		again  bool
	}{{"approved", false}, {"rejected", false}, {"pending", true}} {
		t.Run(tc.status, func(t *testing.T) {
			session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v1/deploy-approvals/apr_1" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"apr_1","status":"` + tc.status + `"}`))
			})
			res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "wait_for_deploy_approval", Arguments: map[string]any{"id": "apr_1", "max_wait_seconds": 1}})
			if err != nil {
				t.Fatal(err)
			}
			var got waitForApprovalOutput
			decodeStructured(t, res, &got)
			if got.Status != tc.status || got.PollAgain != tc.again {
				t.Fatalf("got %+v", got)
			}
		})
	}
}
