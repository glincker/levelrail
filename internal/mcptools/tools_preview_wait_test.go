package mcptools

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

func previewWait(t *testing.T, args map[string]any, replies ...apiclient.PreviewEnvironmentResource) *mcp.CallToolResult {
	t.Helper()
	t.Setenv(EnvWaitInterval, "1")
	var mu sync.Mutex
	calls := 0
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/apps/web/previews" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		mu.Lock()
		defer mu.Unlock()
		p := replies[min(calls, len(replies)-1)]
		calls++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]apiclient.PreviewEnvironmentResource{p})
	})
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "wait_for_preview", Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestWaitForPreview(t *testing.T) {
	deploying := apiclient.PreviewEnvironmentResource{AppName: "web", PRNumber: 7, Status: "deploying"}
	active := apiclient.PreviewEnvironmentResource{AppName: "web", PRNumber: 7, Status: "active", State: "running", Domain: "pr7.example.test"}
	failed := apiclient.PreviewEnvironmentResource{AppName: "web", PRNumber: 7, Status: "failed", StatusReason: "build failed", Domain: "pr7.example.test"}
	args := map[string]any{"name": "web", "pr_number": 7}

	cases := []struct {
		name    string
		replies []apiclient.PreviewEnvironmentResource
		want    waitForPreviewOutput
	}{
		{"becomes active", []apiclient.PreviewEnvironmentResource{deploying, active},
			waitForPreviewOutput{App: "web", PR: 7, Status: "active", State: "running", URL: "https://pr7.example.test"}},
		{"failed has cause and no url", []apiclient.PreviewEnvironmentResource{failed},
			waitForPreviewOutput{App: "web", PR: 7, Status: "failed", Failure: "build failed"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got waitForPreviewOutput
			decodeStructured(t, previewWait(t, args, tc.replies...), &got)
			if got != tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestWaitForPreviewUnknownPRIsError(t *testing.T) {
	other := apiclient.PreviewEnvironmentResource{AppName: "web", PRNumber: 1, Status: "active"}
	if res := previewWait(t, map[string]any{"name": "web", "pr_number": 7}, other); !res.IsError {
		t.Error("want an error result for a pull request with no preview")
	}
}
