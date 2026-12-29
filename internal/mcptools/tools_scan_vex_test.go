package mcptools

import (
	"context"
	"net/http"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestScanVEXTool(t *testing.T) {
	var seen string
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		seen = r.Method + " " + r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"@context":"https://openvex.dev/ns/v0.2.0","statements":[]}`))
	})

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "get_scan_exceptions_vex", Arguments: map[string]any{"app": "web", "status": "not_affected"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var out scanVEXOutput
	decodeStructured(t, result, &out)
	if seen != "GET /api/v1/apps/web/supply-chain/vex?status=not_affected" {
		t.Fatalf("request = %q", seen)
	}
	if out.Document["@context"] != "https://openvex.dev/ns/v0.2.0" {
		t.Fatalf("document = %v", out.Document)
	}
}
