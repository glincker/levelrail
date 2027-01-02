package mcptools

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestReadOnlyServerRefusesPresignedUpload(t *testing.T) {
	calls := 0
	session := newTestSessionWithOptions(t, Options{Mode: ModeReadOnly}, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"url":"https://example.test/o","method":"GET","expires_at":"2026-01-01T00:00:00Z"}`))
	})
	for _, args := range []map[string]any{
		{"bucket_id": "b1", "key": "k", "method": "PUT"},
		{"bucket_id": "b1", "key": "k", "method": "put"},
		{"bucket_id": "b1", "key": "k", "Method": "PUT"},
		{"bucket_id": "b1", "key": "k", "method": "DELETE"},
	} {
		if res := call(t, session, "presign_bucket_object", args); !res.IsError || calls != 0 {
			t.Fatalf("args %v: error = %v, api calls = %d", args, res.IsError, calls)
		}
	}
	if res := call(t, session, "presign_bucket_object", map[string]any{"bucket_id": "b1", "key": "k", "method": "GET"}); res.IsError || calls == 0 {
		t.Fatalf("GET: error = %v, api calls = %d", res.IsError, calls)
	}
}

func TestReadOnlyArgsRefusePresignedUpload(t *testing.T) {
	for args, refused := range map[string]bool{`{}`: false, `{"method":"GET"}`: false, `{"method":"PUT"}`: true} {
		reached := false
		h := readOnlyArgsMiddleware(func(context.Context, string, mcp.Request) (mcp.Result, error) {
			reached = true
			return &mcp.CallToolResult{}, nil
		})
		_, err := h(context.Background(), "tools/call", &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{
			Name: "presign_bucket_object", Arguments: json.RawMessage(args),
		}})
		if err != nil || reached == refused {
			t.Errorf("%s: reached=%v err=%v, want refused=%v", args, reached, err, refused)
		}
	}
}
