package mcptools

import (
	"context"
	"net/http"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestRetryAppReleaseDoesNotRestart(t *testing.T) {
	retried := false
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/apps/web/processes/release/retry":
			retried = true
			w.WriteHeader(http.StatusAccepted)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "retry_app_release", Arguments: map[string]any{"name": "web"}})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError || !retried {
		t.Fatalf("retried = %v, result = %s", retried, toolResultText(result))
	}
}
