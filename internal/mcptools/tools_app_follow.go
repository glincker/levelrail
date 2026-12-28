package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type appFollowInput struct {
	Name string `json:"name" jsonschema:"the app's name"`
}

func registerAppFollowTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 14d68074d1f3
	for _, t := range []struct {
		name, description string
		follow            bool
	}{
		{"follow_app", "Follow an app: browser push on its deploys, failures and rollbacks.", true},
		{"unfollow_app", "Stop following an app.", false},
	} {
		addTool(server, &mcp.Tool{Name: t.name, Description: t.description},
			func(ctx context.Context, _ *mcp.CallToolRequest, in appFollowInput) (*mcp.CallToolResult, apiclient.AppFollow, error) {
				out, err := client.SetAppFollow(ctx, in.Name, t.follow)
				if err != nil {
					return nil, apiclient.AppFollow{}, fmt.Errorf("%s %q: %w", t.name, in.Name, err)
				}
				return nil, out, nil
			})
	}
}
