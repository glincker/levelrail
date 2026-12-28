package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type envCodeScanInput struct {
	Name string `json:"name" jsonschema:"app name"`
}

func registerEnvCodeScanTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 19a2fa6e4118
	addTool(server, &mcp.Tool{
		Name:        "scan_env_code",
		Description: "Env names the app's code reads but it lacks, and set names no file uses.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in envCodeScanInput) (*mcp.CallToolResult, apiclient.EnvCodeScan, error) {
		out, err := client.ScanEnvCode(ctx, in.Name)
		if err != nil {
			return nil, apiclient.EnvCodeScan{}, fmt.Errorf("scan env code of %q: %w", in.Name, err)
		}
		return nil, out, nil
	})
}
