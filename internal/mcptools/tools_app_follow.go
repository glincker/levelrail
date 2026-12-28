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

type noFollowInput struct{}

func registerAppFollowTools(server *mcp.Server, client *apiclient.Client) {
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

	addTool(server, &mcp.Tool{
		Name:        "list_followed_apps",
		Description: "Apps this account follows.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ noFollowInput) (*mcp.CallToolResult, apiclient.FollowedApps, error) {
		out, err := client.ListFollowedApps(ctx)
		if err != nil {
			return nil, apiclient.FollowedApps{}, fmt.Errorf("list followed apps: %w", err)
		}
		return nil, out, nil
	})
}
