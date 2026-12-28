package mcptools

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/receiptsig"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestGetDeployReceipt_ReturnsImageSize(t *testing.T) {
	session := newTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/apps/web/deployments/dep_1/receipt" {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(receiptsig.Receipt{
			DeployID:  "dep_1",
			Gate:      []receiptsig.GateStep{},
			ImageSize: &receiptsig.ImageSize{State: receiptsig.ImageSizeUnknown, Summary: "image size unknown"},
		})
	})
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "get_deploy_receipt",
		Arguments: map[string]any{"name": "web", "deploy_id": "dep_1"},
	})
	if err != nil {
		t.Fatalf("CallTool(get_deploy_receipt) error = %v", err)
	}
	var rec receiptsig.Receipt
	decodeStructured(t, result, &rec)
	if rec.ImageSize == nil || rec.ImageSize.Summary != "image size unknown" {
		t.Errorf("image_size = %+v", rec.ImageSize)
	}
}
