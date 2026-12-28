package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type functionPreviewsOutput struct {
	Previews []apiclient.FunctionPreview `json:"previews"`
}

func registerFunctionPreviewTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 8b26c96c277f
	addTool(server, &mcp.Tool{
		Name:        "list_function_previews",
		Description: "Pull request previews of a function: URL, status and whether it has its own KV store.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, functionPreviewsOutput, error) {
		p, err := client.ListFunctionPreviews(ctx, in.Name)
		if err != nil {
			return nil, functionPreviewsOutput{}, fmt.Errorf("previews of function %q: %w", in.Name, err)
		}
		return nil, functionPreviewsOutput{Previews: p}, nil
	})
}
