package mcptools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type scanVEXInput struct {
	App     string `json:"app" jsonschema:"app name"`
	Status  string `json:"status,omitempty" jsonschema:"affected (default) or not_affected"`
	Product string `json:"product,omitempty" jsonschema:"package URL your scanner uses for the image"`
}

type scanVEXOutput struct {
	Document map[string]any `json:"document" jsonschema:"OpenVEX document"`
}

func registerScanVEXTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 819d145d65d0
	addTool(server, &mcp.Tool{
		Name:        "get_scan_exceptions_vex",
		Description: "OpenVEX document of an app's accepted vulnerability findings; expired exceptions are left out.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in scanVEXInput) (*mcp.CallToolResult, scanVEXOutput, error) {
		raw, err := client.GetScanExceptionsVEX(ctx, in.App, in.Status, in.Product)
		if err != nil {
			return nil, scanVEXOutput{}, fmt.Errorf("get vex of %q: %w", in.App, err)
		}
		var out scanVEXOutput
		if err := json.Unmarshal(raw, &out.Document); err != nil {
			return nil, scanVEXOutput{}, fmt.Errorf("decode vex of %q: %w", in.App, err)
		}
		return nil, out, nil
	})
}
