package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type appRefsInput struct {
	Name string `json:"name" jsonschema:"app name"`
}

func registerAppRefTools(server *mcp.Server, client *apiclient.Client) {
	// ref: be56b29a9693
	addTool(server, &mcp.Tool{
		Name:        "list_app_refs",
		Description: "Addresses of other apps usable as env values ${apps.NAME.url} or ${apps.NAME.internal_url}, and the references set.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appRefsInput) (*mcp.CallToolResult, apiclient.AppRefs, error) {
		out, err := client.ListAppRefs(ctx, in.Name)
		if err != nil {
			return nil, apiclient.AppRefs{}, fmt.Errorf("list app references of %q: %w", in.Name, err)
		}
		return nil, out, nil
	})
}
